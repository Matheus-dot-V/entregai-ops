// Package securitysuite contém a suíte de segurança T1–T7 do delivery bot.
//
// Os testes sobem o sistema real (store SQLite, migrações, orquestrador, fila,
// messenger fake e Admin API) e exercitam as fronteiras não confiáveis:
// configuração, WhatsApp/LLM, sessão/CSRF/RBAC, dinheiro/estoque/estado,
// segredos/logs, upload de comprovante, limites e orçamento.
package securitysuite
