// Package main inicia o bot de delivery, a Admin API e a hospedagem do painel.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"deliverybot/internal/adminapi"
	"deliverybot/internal/config"
	"deliverybot/internal/debounce"
	"deliverybot/internal/llm"
	"deliverybot/internal/logging"
	"deliverybot/internal/messenger"
	"deliverybot/internal/notify"
	"deliverybot/internal/orchestrator"
	"deliverybot/internal/queue"
	"deliverybot/internal/store"
)

// version é sobrescrita em tempo de build com -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "erro fatal: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	logger, err := logging.New(logging.Options{Level: cfg.Log.Level, Format: cfg.Log.Format})
	if err != nil {
		return err
	}
	slog.SetDefault(logger)

	logger.Info("iniciando delivery bot",
		"versao", version,
		"app_env", cfg.AppEnv,
		"http_addr", cfg.HTTPAddr,
		"db_path", cfg.DB.Path,
		"timezone", cfg.Location.String(),
		"whatsapp", cfg.WhatsApp.Provider,
	)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DB.Path, store.Options{BusyTimeout: cfg.DB.BusyTimeout})
	if err != nil {
		return fmt.Errorf("banco de dados: %w", err)
	}
	defer func() {
		if err := st.Close(); err != nil {
			logger.Error("falha ao fechar banco", "err", err)
		}
	}()

	applied, err := st.Migrate(ctx)
	if err != nil {
		return fmt.Errorf("migrações: %w", err)
	}
	logger.Info("banco pronto", "migracoes_aplicadas", applied, "db_path", st.Path())

	hub := adminapi.NewHub()
	defer hub.Close()

	msg, err := newMessenger(cfg, logger, hub)
	if err != nil {
		return err
	}

	runtimeLLM, err := newLiveLLM(ctx, cfg, st)
	if err != nil {
		return err
	}
	logger.Info("provedor LLM ativo", "provider", runtimeLLM.Name(), "model", runtimeLLM.Model())

	q := queue.New(cfg.Bot.QueueWorkers, cfg.Bot.QueueCapacity)
	deb := debounce.New(cfg.Bot.DebounceWindow, cfg.Bot.DebounceMax)
	startedAt := time.Now().UTC()
	bot := orchestrator.New(orchestrator.Options{
		Config: cfg, Store: st, Messenger: msg, LLM: runtimeLLM,
		Queue: q, Debounce: deb, Publisher: hub, Logger: logger, StartedAt: startedAt,
	})

	api, err := adminapi.New(adminapi.Options{
		Config: cfg, Store: st, Bot: bot, Messenger: msg, LLMConfig: runtimeLLM, Hub: hub,
		Logger: logger, Version: version, StartedAt: startedAt,
	})
	if err != nil {
		return fmt.Errorf("admin api: %w", err)
	}

	go func() {
		if err := bot.Start(ctx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("iniciar mensageria", "err", err)
		}
	}()

	go maintenanceLoop(ctx, st, bot, hub, logger)

	var httpSrv *http.Server
	httpErr := make(chan error, 1)
	if cfg.HTTPAddr != "" {
		httpSrv = &http.Server{
			Addr:              cfg.HTTPAddr,
			Handler:           api.Handler(),
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       15 * time.Second,
			// WriteTimeout fica zero para permitir o stream SSE de longa duração.
			WriteTimeout:   0,
			IdleTimeout:    120 * time.Second,
			MaxHeaderBytes: 1 << 20,
		}
		ln, err := net.Listen("tcp", cfg.HTTPAddr)
		if err != nil {
			return fmt.Errorf("ouvir em %s: %w", cfg.HTTPAddr, err)
		}
		logger.Info("servidor http ouvindo", "addr", ln.Addr().String())
		go func() { httpErr <- httpSrv.Serve(ln) }()
	} else {
		logger.Info("servidor http desativado (HTTP_ADDR vazio)")
	}

	select {
	case <-ctx.Done():
		logger.Info("sinal de encerramento recebido")
	case err := <-httpErr:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("servidor http: %w", err)
		}
	}

	if httpSrv != nil {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			logger.Error("desligar servidor http", "err", err)
		} else {
			logger.Info("servidor http encerrado")
		}
	}

	queueCtx, cancelQueue := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancelQueue()
	if err := bot.Close(queueCtx); err != nil {
		logger.Error("drenar fila do bot", "err", err)
	}
	if err := msg.Close(); err != nil {
		logger.Error("fechar mensageria", "err", err)
	}
	api.Close()
	logger.Info("encerrando")
	return nil
}

func newMessenger(cfg config.Config, logger *slog.Logger, pub *adminapi.Hub) (messenger.Messenger, error) {
	switch cfg.WhatsApp.Provider {
	case "fake":
		return messenger.NewFake(logger), nil
	case "whatsmeow":
		return messenger.NewWhatsMeow(messenger.WhatsMeowOptions{
			SessionDBPath: cfg.WhatsApp.SessionDBPath,
			MaxMediaBytes: cfg.WhatsApp.MaxMediaBytes,
			Logger:        logger,
			Publisher:     pub,
		}), nil
	case "disabled", "":
		return messenger.NewDisabled(logger), nil
	default:
		return nil, fmt.Errorf("WHATSAPP_PROVIDER desconhecido: %q", cfg.WhatsApp.Provider)
	}
}

func newLLM(cfg config.Config) (llm.Provider, error) {
	switch cfg.LLM.Provider {
	case "offline", "":
		return llm.Offline{}, nil
	case "openai", "deepseek", "nvidia", "ollama", "lmstudio", "groq", "openrouter", "openai-compatible":
		return llm.NewOpenAI(llm.OpenAIOptions{
			ProviderName: cfg.LLM.Provider,
			BaseURL:      cfg.LLM.BaseURL, APIKey: cfg.LLM.APIKey, Model: cfg.LLM.Model,
			Timeout: cfg.LLM.Timeout, MaxTokens: cfg.LLM.MaxTokens, Temperature: cfg.LLM.Temperature,
		})
	default:
		return nil, fmt.Errorf("LLM_PROVIDER desconhecido: %q", cfg.LLM.Provider)
	}
}

// maintenanceLoop expira pedidos e limpa dados efêmeros periodicamente.
func maintenanceLoop(ctx context.Context, st *store.Store, bot *orchestrator.Service, hub *adminapi.Hub, logger *slog.Logger) {
	expire := time.NewTicker(30 * time.Second)
	defer expire.Stop()
	cleanup := time.NewTicker(6 * time.Hour)
	defer cleanup.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-expire.C:
			now := time.Now().UTC()
			orders, err := st.ExpireOrders(ctx, now)
			if err != nil {
				logger.Warn("expirar pedidos", "err", err)
				continue
			}
			for _, o := range orders {
				hub.Publish(notify.Event{Type: "order.updated", At: now, Data: map[string]any{
					"order_id": o.ID, "code": o.Code, "status": string(o.Status),
				}})
				if bot != nil {
					go bot.NotifyOrderExpired(context.Background(), o.ID)
				}
			}
			if len(orders) > 0 {
				logger.Info("pedidos expirados", "quantidade", len(orders))
			}
		case <-cleanup.C:
			now := time.Now().UTC()
			if n, err := st.DeleteExpiredSessions(ctx, now); err != nil {
				logger.Warn("limpar sessões", "err", err)
			} else if n > 0 {
				logger.Debug("sessões expiradas removidas", "quantidade", n)
			}
			if n, err := st.CleanupLoginAttempts(ctx, now.Add(-7*24*time.Hour)); err != nil {
				logger.Warn("limpar tentativas de login", "err", err)
			} else if n > 0 {
				logger.Debug("tentativas de login removidas", "quantidade", n)
			}
			if n, err := st.CleanupProcessed(ctx, now.Add(-7*24*time.Hour)); err != nil {
				logger.Warn("limpar deduplicação", "err", err)
			} else if n > 0 {
				logger.Debug("mensagens deduplicadas removidas", "quantidade", n)
			}
		}
	}
}
