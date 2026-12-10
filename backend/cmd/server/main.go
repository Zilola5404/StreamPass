// Command server is the StreamPass backend's composition root: it loads
// config, constructs every infrastructure adapter and application service,
// wires them together via constructor injection, and starts the HTTP
// server. No business logic lives here — only wiring (Clean Architecture:
// the one place allowed to know about every layer at once).
package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"

	adminsvc "streampass/backend/internal/application/admin"
	authsvc "streampass/backend/internal/application/auth"
	billingsvc "streampass/backend/internal/application/billing"
	configsvcpkg "streampass/backend/internal/application/configsvc"
	diagsvc "streampass/backend/internal/application/diag"
	exclusionsvc "streampass/backend/internal/application/exclusion"
	paymentssvc "streampass/backend/internal/application/payments"
	relaysvc "streampass/backend/internal/application/relay"
	rulesvc "streampass/backend/internal/application/rule"
	telemetrysvc "streampass/backend/internal/application/telemetry"
	"streampass/backend/internal/domain/subscription"
	"streampass/backend/internal/domain/user"
	"streampass/backend/internal/infrastructure/http/handler"
	"streampass/backend/internal/infrastructure/http/middleware"
	"streampass/backend/internal/infrastructure/http/router"
	"streampass/backend/internal/infrastructure/hysteria"
	"streampass/backend/internal/infrastructure/mail"
	"streampass/backend/internal/infrastructure/payment/platega"
	"streampass/backend/internal/infrastructure/payment/telegram"
	"streampass/backend/internal/infrastructure/payment/yookassa"
	"streampass/backend/internal/infrastructure/postgres"
	"streampass/backend/internal/infrastructure/redisclient"
	"streampass/backend/internal/infrastructure/security"
	"streampass/shared/config"
	"streampass/shared/idgen"
	"streampass/shared/logger"
)

func main() {
	if err := run(); err != nil {
		slog.Error("server exited with error", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func run() error {
	configPath := envOr("CONFIG_PATH", "config.yaml")
	cfg, err := config.NewFileLoader(configPath).Load()
	if err != nil {
		return err
	}
	operators, err := validateCredentials(cfg.StringOr("jwt.secret", ""), cfg.StringOr("admin.api_key", ""), cfg.StringOr("admin.operator_keys", ""))
	if err != nil {
		return err
	}

	log := logger.New("backend", cfg.StringOr("server.log_level", "info"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	db, err := postgres.Open(postgres.PoolConfig{
		DSN:             buildPostgresDSN(cfg),
		MaxOpenConns:    cfg.IntOr("database.max_open_conns", 20),
		MaxIdleConns:    cfg.IntOr("database.max_idle_conns", 5),
		ConnMaxLifetime: cfg.DurationOr("database.conn_max_lifetime", 30*time.Minute),
	})
	if err != nil {
		return err
	}
	defer db.Close()

	if err := postgres.Migrate(ctx, db); err != nil {
		return err
	}

	redis := redisclient.New(redisclient.Config{
		Addr:     cfg.StringOr("redis.addr", "localhost:6379"),
		Password: cfg.StringOr("redis.password", ""),
	})

	var resetMailer authsvc.ResetMailer
	var reminderSender billingsvc.ReminderSender
	if host := cfg.StringOr("smtp.host", ""); host != "" {
		sender, err := mail.NewResetSender(host, cfg.IntOr("smtp.port", 587),
			cfg.StringOr("smtp.from", ""), cfg.StringOr("smtp.username", ""), cfg.StringOr("smtp.password", ""))
		if err != nil {
			return err
		}
		resetMailer = sender
		if cfg.BoolOr("billing.email_reminders_enabled", false) {
			reminderSender = sender
		}
	}
	var access *relaysvc.Access
	var relaySessions *hysteria.Sessions
	if key := cfg.StringOr("relay_access.key", ""); key != "" {
		access, err = relaysvc.NewAccess(postgres.NewUserRepository(db), key, time.Now)
		if err != nil {
			return err
		}
		relaySessions, err = hysteria.NewSessions(cfg.StringOr("relay_access.stats_url", ""),
			cfg.StringOr("relay_access.stats_secret", ""), access)
		if err != nil {
			return err
		}
	}
	deps, err := buildDeps(ctx, cfg, db, redis, log, resetMailer, reminderSender, access)
	if err != nil {
		return err
	}
	deps.AdminOperators = operators
	if access != nil {
		listener, err := net.Listen("tcp", cfg.StringOr("relay_access.listen", "127.0.0.1:8090"))
		if err != nil {
			return err
		}
		mux := http.NewServeMux()
		mux.HandleFunc("POST /auth", deps.Relay.Authenticate)
		private := &http.Server{
			Handler: middleware.LimitBody(4096)(mux), ReadHeaderTimeout: 2 * time.Second,
			ReadTimeout: 4 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 15 * time.Second,
		}
		defer private.Close()
		go func() {
			if err := private.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Error(ctx, err)
			}
		}()
		go relaySessions.Run(ctx, log)
	}
	go deps.Diag.RunRetention(ctx)

	if tg := telegram.New(cfg.StringOr("billing.telegram_bot_token", "")); tg.Enabled() {
		publicURL := strings.TrimRight(cfg.StringOr("billing.public_url", ""), "/")
		secret := cfg.StringOr("billing.telegram_webhook_secret", "")
		if publicURL != "" {
			wh := publicURL + "/api/v1/payments/telegram/webhook"
			if err := tg.SetWebhook(ctx, wh, secret); err != nil {
				log.Error(ctx, err)
			} else {
				log.Info(ctx, "telegram webhook registered", slog.String("url", wh))
			}
		}
	}

	srv := &http.Server{
		Addr:              ":" + intToStr(cfg.IntOr("server.http_port", 8080)),
		Handler:           router.New(deps),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      45 * time.Second,
		IdleTimeout:       90 * time.Second,
	}

	return serveWithGracefulShutdown(ctx, srv, log)
}

var operatorName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,31}$`)

func validateCredentials(jwt, adminKey, operatorKeys string) ([]middleware.AdminCredential, error) {
	validKey := func(value string) bool {
		return len(value) >= 32 && !strings.ContainsAny(value, " \r\n\t") && value != "change-me-to-a-long-random-string"
	}
	if !validKey(jwt) {
		return nil, errors.New("JWT_SECRET must be a non-default secret of at least 32 bytes without whitespace")
	}
	if !validKey(adminKey) || adminKey == jwt {
		return nil, errors.New("ADMIN_API_KEY must be a separate non-default secret of at least 32 bytes without whitespace")
	}
	if operatorKeys == "" {
		return nil, nil
	}
	usedNames := make(map[string]bool)
	usedKeys := map[string]bool{adminKey: true, jwt: true}
	var operators []middleware.AdminCredential
	for _, entry := range strings.Split(operatorKeys, ",") {
		name, key, ok := strings.Cut(strings.TrimSpace(entry), "=")
		if !ok || !operatorName.MatchString(name) || strings.HasPrefix(name, "key-") || usedNames[name] ||
			!validKey(key) || usedKeys[key] {
			return nil, errors.New("ADMIN_OPERATOR_KEYS must use unique operator names and strong keys in name=key entries")
		}
		usedNames[name], usedKeys[key] = true, true
		operators = append(operators, middleware.AdminCredential{Actor: name, Key: key})
	}
	return operators, nil
}

// buildDeps constructs every infrastructure adapter and application
// service and returns the router.Deps struct main() hands to router.New.
// Kept as one function (rather than spread across main) so the full
// dependency graph is visible in one place.
func buildDeps(ctx context.Context, cfg *config.Config, db *sql.DB, redis *redisclient.Client, log *logger.Logger, resetMailer authsvc.ResetMailer, reminderSender billingsvc.ReminderSender, access *relaysvc.Access) (router.Deps, error) {
	// --- Infrastructure adapters ---
	userRepo := postgres.NewUserRepository(db)
	deviceRepo := postgres.NewDeviceRepository(db)
	auditRepo := postgres.NewAuditRepository(db)
	ruleRepo := postgres.NewRuleRepository(db)
	relayRepo := postgres.NewRelayRepository(db)
	telemetryRepo := postgres.NewTelemetryRepository(db)
	appConfigRepo := postgres.NewAppConfigRepository(db)
	paymentRepo := postgres.NewPaymentRepository(db)
	exclusionRepo := postgres.NewExclusionRepository(db)
	diagRepo := postgres.NewDiagRepository(db)

	hasher := security.NewArgon2Hasher()
	tokens := security.NewJWTTokenIssuer(
		cfg.StringOr("jwt.secret", ""),
		cfg.DurationOr("jwt.access_ttl", 15*time.Minute),
		cfg.DurationOr("jwt.refresh_ttl", 720*time.Hour),
	)
	sessions := redisclient.NewSessionStore(redis)
	resetTokens := redisclient.NewResetTokenStore(redis)

	yooProvider := yookassa.New(yookassa.Config{
		ShopID:    cfg.StringOr("billing.yookassa_shop_id", ""),
		SecretKey: cfg.StringOr("billing.yookassa_secret_key", ""),
		ReturnURL: cfg.StringOr("billing.yookassa_return_url", ""),
	})
	// Legacy providers remain available for verification of existing payments.
	var plategaProv *platega.Provider
	if mid := cfg.StringOr("billing.platega_merchant_id", ""); mid != "" {
		plategaProv = platega.New(platega.Config{
			MerchantID: mid,
			Secret:     cfg.StringOr("billing.platega_secret", ""),
		})
	}

	tgBot := telegram.New(cfg.StringOr("billing.telegram_bot_token", ""))
	starsPlans := telegram.DefaultStarsPlans()
	if v := cfg.IntOr("billing.stars_month", 0); v > 0 {
		starsPlans[0].Stars = v
	}
	if v := cfg.IntOr("billing.stars_quarter", 0); v > 0 {
		starsPlans[1].Stars = v
	}
	if v := cfg.IntOr("billing.stars_year", 0); v > 0 {
		starsPlans[2].Stars = v
	}
	tgProvider := telegram.NewProvider(tgBot, starsPlans)

	// --- Application services ---
	registerUC := authsvc.NewRegisterUseCase(userRepo, hasher, idGeneratorAdapter{}, authsvc.SystemClock{}, log).
		WithTrialHours(cfg.IntOr("billing.trial_hours", authsvc.DefaultTrialHours))
	// Default device cap matches Personal Basic / trial (BILLING-002). Pro/Business raise via plan_code.
	maxDevices := cfg.IntOr("auth.max_devices", subscription.MaxDevicesForPlan(subscription.PlanPersonalBasic))
	if maxDevices <= 0 {
		maxDevices = 2
	}
	loginUC, err := authsvc.NewLoginUseCase(userRepo, deviceRepo, hasher, tokens, sessions, authsvc.SystemClock{}, maxDevices, log)
	if err != nil {
		return router.Deps{}, err
	}
	logoutUC := authsvc.NewLogoutUseCase(tokens, sessions, log)
	refreshUC := authsvc.NewRefreshUseCase(userRepo.FindByID, tokens, sessions, log)
	getProfileUC := authsvc.NewGetProfileUseCase(userRepo, log)
	changePasswordUC := authsvc.NewChangePasswordUseCase(userRepo, hasher, sessions, authsvc.SystemClock{}, log)
	deleteAccountUC := authsvc.NewDeleteAccountUseCase(userRepo, hasher, sessions, log)
	forgotPasswordUC := authsvc.NewForgotPasswordUseCase(userRepo, resetTokens, resetMailer, log)
	go forgotPasswordUC.RunDelivery(ctx)
	resetPasswordUC := authsvc.NewResetPasswordUseCase(userRepo, hasher, resetTokens, sessions, authsvc.SystemClock{}, log)
	listDevicesUC := authsvc.NewListDevicesUseCase(deviceRepo, maxDevices, log)
	revokeDeviceUC := authsvc.NewRevokeDeviceUseCase(deviceRepo, sessions, log)
	authService := authsvc.NewService(
		registerUC, loginUC, logoutUC, refreshUC,
		getProfileUC, changePasswordUC, deleteAccountUC,
		forgotPasswordUC, resetPasswordUC,
		listDevicesUC, revokeDeviceUC,
	)

	ruleService := rulesvc.NewService(ruleRepo, rulesvc.SystemClock{}, log)
	relayService := relaysvc.NewService(relayRepo, log)
	telemetryService := telemetrysvc.NewService(telemetryRepo, telemetrysvc.SystemClock{}, log)
	configService := configsvcpkg.NewService(appConfigRepo, configsvcpkg.SystemClock{}, log)
	adminUserService := adminsvc.NewUserService(userRepo, sessions, auditRepo, adminsvc.SystemClock{}, log)

	billingPlans := make([]billingsvc.Plan, 0, len(starsPlans))
	for _, plan := range starsPlans {
		billingPlans = append(billingPlans, billingsvc.Plan{
			Code: plan.Code, Title: plan.Title, AmountRUB: int64(plan.Stars),
			PeriodDays: plan.PeriodDays, Currency: "XTR",
		})
	}
	orderRepo := postgres.NewOrderRepository(db)
	billingService := billingsvc.NewService(userRepo, paymentRepo, orderRepo, yooProvider, billingPlans, billingsvc.SystemClock{}, log)
	telegramSecret := cfg.StringOr("billing.telegram_webhook_secret", "")
	var paymentsHandler *handler.PaymentsHandler
	if tgBot.Enabled() && telegramSecret != "" && !strings.HasPrefix(telegramSecret, "${") {
		billingService.SetTelegramInvoicer(tgProvider)
		paymentsService := paymentssvc.NewService(
			billingService, tgBot, tgProvider, userRepo, paymentRepo, "", starsPlans, log,
		)
		paymentsHandler = handler.NewPaymentsHandler(paymentsService, telegramSecret)
	}
	exclusionService := exclusionsvc.NewService(exclusionRepo, log)
	diagService := diagsvc.NewService(diagRepo, diagsvc.SystemClock{}, log)

	billingHandler := handler.NewBillingHandler(billingService, cfg.StringOr("billing.webhook_secret", ""))
	reminders := billingsvc.NewReminders(userRepo, reminderSender, log)
	billingHandler.SetReminders(reminders)
	go reminders.Run(ctx)
	billingService.SetCardCheckoutEnabled(false)
	if plategaProv != nil {
		billingHandler.SetPlategaAuth(plategaProv.VerifyCallbackHeaders)
		billingService.SetWebhookProvider("platega", plategaProv)
	}
	billingService.SetWebhookProvider("yookassa", yooProvider)

	return router.Deps{
		Auth:            handler.NewAuthHandler(authService),
		Rule:            handler.NewRuleHandler(ruleService),
		Relay:           handler.NewRelayHandler(relayService, billingService, access),
		Telemetry:       handler.NewTelemetryHandler(telemetryService),
		Config:          handler.NewConfigHandler(configService),
		Billing:         billingHandler,
		Payments:        paymentsHandler,
		Exclusion:       handler.NewExclusionHandler(exclusionService),
		Health:          handler.NewHealthHandler(db.PingContext, redis.Ping),
		Admin:           handler.NewAdminHandler(adminUserService),
		Diag:            handler.NewDiagHandler(diagService),
		TokenVerifier:   tokens,
		AdminKey:        cfg.StringOr("admin.api_key", ""),
		Log:             log,
		PurchaseFunnel:  paymentRepo.PurchaseFunnel,
		PublicRateLimit: cfg.IntOr("rate_limit.public_requests_per_window", 20),
		PublicWindow:    cfg.DurationOr("rate_limit.public_window", time.Minute),
	}, nil
}

// idGeneratorAdapter adapts shared/idgen to the auth.IDGenerator port.
type idGeneratorAdapter struct{}

func (idGeneratorAdapter) NewID() user.ID { return user.ID(idgen.New()) }

func buildPostgresDSN(cfg *config.Config) string {
	return "host=" + cfg.StringOr("database.host", "localhost") +
		" port=" + intToStr(cfg.IntOr("database.port", 5432)) +
		" dbname=" + cfg.StringOr("database.name", "streampass") +
		" user=" + cfg.StringOr("database.user", "streampass") +
		" password=" + cfg.StringOr("database.password", "") +
		" sslmode=" + cfg.StringOr("database.sslmode", "disable")
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func intToStr(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// serveWithGracefulShutdown runs srv until SIGINT/SIGTERM, then drains
// in-flight requests within a bounded timeout before returning.
func serveWithGracefulShutdown(ctx context.Context, srv *http.Server, log *logger.Logger) error {
	errCh := make(chan error, 1)
	go func() {
		log.Info(ctx, "http server starting", slog.String("addr", srv.Addr))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-errCh:
		return err
	case <-sigCh:
		log.Info(ctx, "shutdown signal received")
	}

	shutdownCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
