// Comando seed popula um banco novo com dados de demonstração: administrador,
// cardápio, área de entrega e configurações básicas. É idempotente.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"deliverybot/internal/auth"
	"deliverybot/internal/config"
	"deliverybot/internal/domain"
	"deliverybot/internal/store"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "erro no seed: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	st, err := store.Open(ctx, cfg.DB.Path, store.Options{BusyTimeout: cfg.DB.BusyTimeout})
	if err != nil {
		return fmt.Errorf("abrir banco: %w", err)
	}
	defer st.Close()
	if _, err := st.Migrate(ctx); err != nil {
		return fmt.Errorf("migrações: %w", err)
	}

	now := time.Now().UTC()
	if err := seedAdmin(ctx, st, now); err != nil {
		return err
	}
	if err := seedSettings(ctx, st, now); err != nil {
		return err
	}
	if err := seedCatalog(ctx, st, now); err != nil {
		return err
	}
	if err := seedAreas(ctx, st, now); err != nil {
		return err
	}
	fmt.Printf("seed concluído no banco %s\n", st.Path())
	fmt.Printf("login: %s / senha: %s\n", env("SEED_ADMIN_EMAIL", "admin@entrega.local"), env("SEED_ADMIN_PASSWORD", "Entregai!Demo2026"))
	return nil
}

func seedAdmin(ctx context.Context, st *store.Store, now time.Time) error {
	email := auth.NormalizeEmail(env("SEED_ADMIN_EMAIL", "admin@entrega.local"))
	if _, err := st.GetUserByEmail(ctx, email); err == nil {
		fmt.Printf("admin já existe: %s\n", email)
		return nil
	} else if !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	password := env("SEED_ADMIN_PASSWORD", "Entregai!Demo2026")
	if err := auth.ValidatePassword(password); err != nil {
		return fmt.Errorf("SEED_ADMIN_PASSWORD: %w", err)
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	user, err := st.CreateUser(ctx, email, "Admin Demo", hash, domain.RoleAdmin, now)
	if err != nil {
		return fmt.Errorf("criar admin: %w", err)
	}
	fmt.Printf("admin criado: %s (id %d)\n", user.Email, user.ID)
	return nil
}

func seedSettings(ctx context.Context, st *store.Store, now time.Time) error {
	current, err := st.GetSettings(ctx)
	if err != nil {
		return err
	}
	in := *current
	in.StoreName = env("SEED_STORE_NAME", "Entregaí Demo")
	in.PixKey = env("SEED_PIX_KEY", "demo@entrega.local")
	in.PixHolder = env("SEED_PIX_HOLDER", "Entregaí Demo LTDA")
	in.MinOrderCents = 3000
	in.PrepTimeMin = 35
	in.OpenOverride = domain.OpenAlways
	if in.Hours == nil || len(in.Hours) == 0 {
		in.Hours = domain.DefaultHours()
	}
	if in.Messages == nil {
		in.Messages = domain.DefaultMessages()
	}
	updated, err := st.UpdateSettings(ctx, in, current.Version, now)
	if err != nil {
		return fmt.Errorf("configurações: %w", err)
	}
	fmt.Printf("configurações: %s (versão %d)\n", updated.StoreName, updated.Version)
	return nil
}

func seedCatalog(ctx context.Context, st *store.Store, now time.Time) error {
	count, err := st.CountItems(ctx)
	if err != nil {
		return err
	}
	if count > 0 {
		fmt.Printf("catálogo já tem %d itens; mantido\n", count)
		return nil
	}
	pizzas, err := st.CreateCategory(ctx, "Pizzas", 1, true, now)
	if err != nil {
		return err
	}
	bebidas, err := st.CreateCategory(ctx, "Bebidas", 2, true, now)
	if err != nil {
		return err
	}
	combos, err := st.CreateCategory(ctx, "Combos", 3, true, now)
	if err != nil {
		return err
	}

	items := []store.ItemInput{
		{
			CategoryID: pizzas.ID, Name: "Pizza Margherita", Description: "Molho de tomate, muçarela e manjericão.",
			PriceCents: 4590, StockQty: 30, TrackStock: true, Active: true, Position: 1,
			Aliases: []string{"margherita", "margarita", "pizza de mussarela"},
			Extras: []store.ExtraInput{
				{Name: "Borda catupiry", PriceCents: 800, Active: true, MaxQty: 1},
				{Name: "Queijo extra", PriceCents: 600, Active: true, MaxQty: 2},
			},
		},
		{
			CategoryID: pizzas.ID, Name: "Pizza Calabresa", Description: "Calabresa fatiada, cebola e orégano.",
			PriceCents: 4790, StockQty: 30, TrackStock: true, Active: true, Position: 2,
			Aliases: []string{"calabresa", "pizza de calabresa"},
			Extras: []store.ExtraInput{
				{Name: "Borda catupiry", PriceCents: 800, Active: true, MaxQty: 1},
			},
		},
		{
			CategoryID: pizzas.ID, Name: "Pizza Quatro Queijos", Description: "Muçarela, provolone, parmesão e gorgonzola.",
			PriceCents: 5290, StockQty: 20, TrackStock: true, Active: true, Position: 3,
			Aliases: []string{"quatro queijos", "4 queijos"},
		},
		{
			CategoryID: bebidas.ID, Name: "Refrigerante Cola 2L", Description: "Garrafa de 2 litros gelada.",
			PriceCents: 1290, StockQty: 60, TrackStock: true, Active: true, Position: 1,
			Aliases: []string{"coca", "coca cola", "refri"},
		},
		{
			CategoryID: bebidas.ID, Name: "Suco de Laranja 1L", Description: "Suco natural, sem açúcar.",
			PriceCents: 990, StockQty: 25, TrackStock: true, Active: true, Position: 2,
			Aliases: []string{"suco", "laranja"},
		},
		{
			CategoryID: combos.ID, Name: "Combo Pizza + Refri", Description: "Pizza margherita e refrigerante 2L.",
			PriceCents: 5490, StockQty: 15, TrackStock: true, Active: true, Position: 1,
			Aliases: []string{"combo", "pizza e refri"},
		},
	}
	for _, in := range items {
		it, err := st.CreateItem(ctx, in, now)
		if err != nil {
			return fmt.Errorf("criar item %q: %w", in.Name, err)
		}
		fmt.Printf("item criado: #%d %s (%s)\n", it.ID, it.Name, domain.FormatBRL(it.PriceCents))
	}
	return nil
}

func seedAreas(ctx context.Context, st *store.Store, now time.Time) error {
	areas, err := st.ListDeliveryAreas(ctx, true)
	if err != nil {
		return err
	}
	if len(areas) > 0 {
		fmt.Printf("áreas de entrega já existem: %d\n", len(areas))
		return nil
	}
	inputs := []store.DeliveryAreaInput{
		{Name: "Centro", CEPPrefixes: "01000,20000", FeeCents: 500, ETAMinMinutes: 25, ETAMaxMinutes: 40, MinOrderCents: 3000, Active: true},
		{Name: "Zona Sul", CEPPrefixes: "04000", FeeCents: 800, ETAMinMinutes: 35, ETAMaxMinutes: 55, MinOrderCents: 4000, Active: true},
	}
	for _, in := range inputs {
		area, err := st.CreateDeliveryArea(ctx, in, now)
		if err != nil {
			return fmt.Errorf("criar área %q: %w", in.Name, err)
		}
		fmt.Printf("área criada: #%d %s (taxa %s)\n", area.ID, area.Name, domain.FormatBRL(area.FeeCents))
	}
	return nil
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
