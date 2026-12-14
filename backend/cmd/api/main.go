package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/kubun/kubun/backend/internal/ai"
	"github.com/kubun/kubun/backend/internal/auth"
	"github.com/kubun/kubun/backend/internal/categories"
	"github.com/kubun/kubun/backend/internal/consent"
	"github.com/kubun/kubun/backend/internal/conversations"
	"github.com/kubun/kubun/backend/internal/e2ee"
	"github.com/kubun/kubun/backend/internal/intelligence"
	"github.com/kubun/kubun/backend/internal/invitations"
	"github.com/kubun/kubun/backend/internal/messages"
	"github.com/kubun/kubun/backend/internal/platform/config"
	"github.com/kubun/kubun/backend/internal/platform/database"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/kubun/kubun/backend/internal/platform/httpx"
	"github.com/kubun/kubun/backend/internal/platform/logger"
	"github.com/kubun/kubun/backend/internal/platform/maintenance"
	"github.com/kubun/kubun/backend/internal/platform/ratelimit"
	"github.com/kubun/kubun/backend/internal/users"
	"github.com/kubun/kubun/backend/internal/worker"
	"github.com/kubun/kubun/backend/internal/ws"
	"go.uber.org/zap"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to load config: %v\n", err)
		os.Exit(1)
	}

	log, err := logger.New(cfg.AppEnv, cfg.LogLevel)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to init logger: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = log.Sync() }()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := database.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("failed to connect to database", zap.Error(err))
		os.Exit(1)
	}
	defer pool.Close()

	if err := database.MigrateUp(ctx, pool); err != nil {
		log.Error("failed to run database migrations", zap.Error(err))
		os.Exit(1)
	}

	isProd := strings.EqualFold(cfg.AppEnv, "production")
	var oidcProvider auth.OIDCProvider
	if cfg.GoogleClientID != "" && cfg.GoogleClientSecret != "" {
		gp, err := auth.NewGoogleOIDCProvider(ctx, cfg.GoogleClientID, cfg.GoogleClientSecret, cfg.GoogleRedirectURL)
		if err != nil {
			log.Error("failed to initialize google oidc provider", zap.Error(err))
			os.Exit(1)
		}
		oidcProvider = gp
	} else {
		log.Warn("google oauth disabled: GOOGLE_CLIENT_ID or GOOGLE_CLIENT_SECRET not set")
	}

	queries := db.New(pool)
	authHandler := auth.NewHandler(
		auth.NewPGAuthRepository(pool),
		oidcProvider,
		log,
		cfg.SessionSecret,
		cfg.FrontendOrigin,
		isProd,
	)
	usersHandler := users.NewHandler(queries, log)
	conversationsHandler := conversations.NewHandler(conversations.NewPGStore(pool), log)
	invitationsHandler := invitations.NewHandler(invitations.NewPGStore(pool), log)
	wsHub := ws.NewHub(cfg.FrontendOrigin, log)

	var aiProvider ai.AIProvider
	if strings.TrimSpace(cfg.GeminiAPIKey) != "" {
		gp, err := ai.NewGeminiProvider(ctx, cfg.GeminiAPIKey, cfg.GeminiModel, cfg.GeminiTimeout, log)
		if err != nil {
			log.Error("failed to initialize gemini provider", zap.Error(err))
			os.Exit(1)
		}
		aiProvider = gp
	}

	aiWorker := worker.New(worker.NewPGStore(pool), aiProvider, wsHub, log)
	aiWorker.Start(ctx)

	cleaner := maintenance.NewCleaner(maintenance.NewPGStore(queries), log)
	cleaner.Start(ctx)

	messagesHandler := messages.NewHandler(messages.NewPGStore(pool, aiWorker), wsHub, log)
	categoriesHandler := categories.NewHandler(queries, log)
	consentHandler := consent.NewHandler(consent.NewPGStore(pool), wsHub, log)
	intelligenceHandler := intelligence.NewHandler(intelligence.NewPGStore(pool), aiWorker, log)
	e2eeHandler := e2ee.NewHandler(e2ee.NewPGStore(pool), wsHub, log)

	deps := routerDeps{
		log:                  log,
		appEnv:               cfg.AppEnv,
		frontendOrigin:       cfg.FrontendOrigin,
		trustedProxyHops:     cfg.TrustedProxyHops,
		readyCheck:           func(c context.Context) error { return pool.Ping(c) },
		sessionStore:         queries,
		authHandler:          authHandler,
		usersHandler:         usersHandler,
		conversationsHandler: conversationsHandler,
		invitationsHandler:   invitationsHandler,
		messagesHandler:      messagesHandler,
		categoriesHandler:    categoriesHandler,
		consentHandler:       consentHandler,
		intelligenceHandler:  intelligenceHandler,
		e2eeHandler:          e2eeHandler,
		wsHub:                wsHub,
	}

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.APIPort),
		Handler:           newRouter(deps),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		log.Warn("api server starting", zap.Int("port", cfg.APIPort), zap.String("env", cfg.AppEnv))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("api server failed", zap.Error(err))
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	log.Warn("api server shutting down")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("api server forced shutdown", zap.Error(err))
		os.Exit(1)
	}
	aiWorker.Wait()
	cleaner.Wait()
	log.Warn("api server stopped")
}

type routerDeps struct {
	log                  *zap.Logger
	appEnv               string
	frontendOrigin       string
	trustedProxyHops     int
	readyCheck           func(context.Context) error
	sessionStore         auth.SessionStore
	authHandler          *auth.Handler
	usersHandler         *users.Handler
	conversationsHandler *conversations.Handler
	invitationsHandler   *invitations.Handler
	messagesHandler      *messages.Handler
	categoriesHandler    *categories.Handler
	consentHandler       *consent.Handler
	intelligenceHandler  *intelligence.Handler
	e2eeHandler          *e2ee.Handler
	wsHub                *ws.Hub
}

func newRouter(deps routerDeps) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(httpx.SecurityHeaders)
	r.Use(httpx.CORSMiddleware(deps.frontendOrigin))
	r.Use(logger.HTTPMiddleware(deps.log, deps.appEnv))
	r.Use(middleware.Recoverer)

	r.Get("/healthz", healthHandler)
	r.Get("/readyz", readyHandler(deps.readyCheck))

	ipKeyFn := func(req *http.Request) string {
		return ratelimit.ClientIPWithProxy(req, deps.trustedProxyHops)
	}
	userKeyFn := func(req *http.Request) string {
		if u, ok := auth.UserFromContext(req.Context()); ok {
			return u.UserID.String()
		}
		return ""
	}

	authIPLimiter := ratelimit.New(30, time.Minute)
	sharedIPLimiter := ratelimit.New(300, time.Minute)
	lookupUserLimiter := ratelimit.New(60, time.Minute)
	msgUserLimiter := ratelimit.New(60, time.Minute)
	writeUserLimiter := ratelimit.New(30, time.Minute)
	inviteJoinUserLimiter := ratelimit.New(10, time.Minute)

	authLimit := authIPLimiter.MiddlewareWithKey(ipKeyFn)
	lookupLimit := ratelimit.HybridMiddleware(lookupUserLimiter, sharedIPLimiter, userKeyFn, ipKeyFn)
	msgSendLimit := ratelimit.HybridMiddleware(msgUserLimiter, sharedIPLimiter, userKeyFn, ipKeyFn)
	writeLimit := ratelimit.HybridMiddleware(writeUserLimiter, sharedIPLimiter, userKeyFn, ipKeyFn)
	inviteJoinLimit := ratelimit.HybridMiddleware(inviteJoinUserLimiter, sharedIPLimiter, userKeyFn, ipKeyFn)

	// Long-lived WebSocket endpoint (must not use HTTP request timeout middleware).
	if deps.wsHub != nil {
		r.Group(func(wr chi.Router) {
			wr.Use(auth.RequireAuth(deps.sessionStore))
			wr.Use(auth.RequireOnboarded)
			wr.Get("/api/v1/ws", deps.wsHub.ServeHTTP)
		})
	}

	r.Route("/api/v1", func(api chi.Router) {
		api.Use(middleware.Timeout(30 * time.Second))
		api.Use(auth.CSRFMiddleware(deps.frontendOrigin))

		if deps.authHandler != nil {
			api.Route("/auth", func(ar chi.Router) {
				ar.Use(authLimit)
				ar.Get("/google", deps.authHandler.GoogleLogin)
				ar.Get("/google/callback", deps.authHandler.GoogleCallback)
				ar.Post("/logout", deps.authHandler.Logout)

				ar.Group(func(pr chi.Router) {
					pr.Use(auth.RequireAuth(deps.sessionStore))
					pr.Get("/session", deps.authHandler.GetSession)
				})
			})
		}

		if deps.usersHandler != nil {
			api.Route("/users", func(ur chi.Router) {
				ur.Use(auth.RequireAuth(deps.sessionStore))
				ur.Post("/username", deps.usersHandler.SetUsername)
				ur.Get("/me", deps.usersHandler.GetMe)
				ur.Patch("/me", deps.usersHandler.UpdateMe)

				ur.Group(func(lr chi.Router) {
					lr.Use(auth.RequireOnboarded)
					lr.Use(lookupLimit)
					lr.Get("/lookup", deps.usersHandler.Lookup)
				})
			})
		}

		if deps.conversationsHandler != nil {
			api.Route("/conversations", func(cr chi.Router) {
				cr.Use(auth.RequireAuth(deps.sessionStore))
				cr.Use(auth.RequireOnboarded)
				cr.Get("/", deps.conversationsHandler.List)
				cr.With(writeLimit).Post("/", deps.conversationsHandler.Create)
				cr.Get("/{id}", deps.conversationsHandler.Get)
				cr.With(writeLimit).Patch("/{id}", deps.conversationsHandler.Update)
				cr.Post("/{id}/leave", deps.conversationsHandler.Leave)
				cr.Get("/{id}/members", deps.conversationsHandler.ListMembers)
				cr.With(writeLimit).Post("/{id}/members", deps.conversationsHandler.AddMember)
				cr.With(writeLimit).Patch("/{id}/members/{userId}", deps.conversationsHandler.UpdateMemberRole)
				cr.Delete("/{id}/members/{userId}", deps.conversationsHandler.RemoveMember)

				if deps.e2eeHandler != nil {
					api.Route("/e2ee", func(er chi.Router) {
						er.Use(auth.RequireAuth(deps.sessionStore))
						er.Use(auth.RequireOnboarded)
						er.Get("/devices", deps.e2eeHandler.ListDevices)
						er.With(writeLimit).Post("/devices", deps.e2eeHandler.RegisterDevice)
						er.Delete("/devices/{id}", deps.e2eeHandler.RevokeDevice)
						er.With(writeLimit).Post("/devices/{id}/key-packages", deps.e2eeHandler.UploadKeyPackages)
						er.With(lookupLimit).Get("/users/{id}/key-packages", deps.e2eeHandler.ClaimKeyPackages)
					})
				}

				if deps.invitationsHandler != nil {
					cr.Get("/{id}/invitations", deps.invitationsHandler.List)
					cr.With(writeLimit).Post("/{id}/invitations", deps.invitationsHandler.Create)
				}

				if deps.messagesHandler != nil {
					cr.Get("/{id}/messages", deps.messagesHandler.List)
					cr.With(msgSendLimit).Post("/{id}/messages", deps.messagesHandler.Send)
					cr.Post("/{id}/read", deps.messagesHandler.MarkRead)
					cr.Get("/{id}/unread", deps.messagesHandler.GetUnread)
				}

				if deps.categoriesHandler != nil {
					cr.With(writeLimit).Put("/{id}/category", deps.categoriesHandler.Assign)
					cr.Delete("/{id}/category", deps.categoriesHandler.Clear)
				}

				if deps.consentHandler != nil {
					cr.Get("/{id}/ai-settings", deps.consentHandler.GetAISettings)
					cr.With(writeLimit).Patch("/{id}/ai-settings", deps.consentHandler.UpdateAISettings)
					cr.With(writeLimit).Post("/{id}/consent", deps.consentHandler.RecordConsent)
				}

				if deps.intelligenceHandler != nil {
					cr.Get("/{id}/intelligence", deps.intelligenceHandler.GetConversation)
					cr.Post("/{id}/intelligence/refresh", deps.intelligenceHandler.Refresh)
				}

				if deps.e2eeHandler != nil {
					cr.Get("/{id}/e2ee/state", deps.e2eeHandler.GetState)
					cr.With(writeLimit).Post("/{id}/e2ee/commits", deps.e2eeHandler.SubmitCommit)
				}
			})
		}

		if deps.intelligenceHandler != nil {
			api.Route("/intelligence", func(intr chi.Router) {
				intr.Use(auth.RequireAuth(deps.sessionStore))
				intr.Use(auth.RequireOnboarded)
				intr.Get("/global", deps.intelligenceHandler.GetGlobal)
				intr.Get("/usage", deps.intelligenceHandler.GetUsage)
			})
		}

		if deps.categoriesHandler != nil {
			api.Route("/categories", func(catr chi.Router) {
				catr.Use(auth.RequireAuth(deps.sessionStore))
				catr.Use(auth.RequireOnboarded)
				catr.Get("/", deps.categoriesHandler.List)
				catr.With(writeLimit).Post("/", deps.categoriesHandler.Create)
				catr.With(writeLimit).Patch("/{id}", deps.categoriesHandler.Update)
				catr.Delete("/{id}", deps.categoriesHandler.Delete)
			})
		}

		if deps.messagesHandler != nil {
			api.Route("/messages", func(mr chi.Router) {
				mr.Use(auth.RequireAuth(deps.sessionStore))
				mr.Use(auth.RequireOnboarded)
				mr.Patch("/{id}", deps.messagesHandler.Edit)
				mr.Delete("/{id}", deps.messagesHandler.Delete)
			})
		}

		if deps.e2eeHandler != nil {
			api.Route("/e2ee", func(er chi.Router) {
				er.Use(auth.RequireAuth(deps.sessionStore))
				er.Use(auth.RequireOnboarded)
				er.Get("/devices", deps.e2eeHandler.ListDevices)
				er.With(writeLimit).Post("/devices", deps.e2eeHandler.RegisterDevice)
				er.Delete("/devices/{id}", deps.e2eeHandler.RevokeDevice)
				er.With(writeLimit).Post("/devices/{id}/key-packages", deps.e2eeHandler.UploadKeyPackages)
				er.With(lookupLimit).Get("/users/{id}/key-packages", deps.e2eeHandler.ClaimKeyPackages)
			})
		}

		if deps.invitationsHandler != nil {
			api.Route("/invitations", func(ir chi.Router) {
				ir.Use(auth.RequireAuth(deps.sessionStore))
				ir.Use(auth.RequireOnboarded)
				ir.Post("/{id}/revoke", deps.invitationsHandler.Revoke)

				ir.Group(func(jr chi.Router) {
					jr.Use(inviteJoinLimit)
					jr.Post("/join", deps.invitationsHandler.Join)
				})
			})
		}
	})

	return r
}

func healthHandler(w http.ResponseWriter, _ *http.Request) {
	writeJSONStatus(w, http.StatusOK, "ok")
}

func readyHandler(check func(context.Context) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if check != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if err := check(ctx); err != nil {
				writeJSONStatus(w, http.StatusServiceUnavailable, "unavailable")
				return
			}
		}
		writeJSONStatus(w, http.StatusOK, "ready")
	}
}

func writeJSONStatus(w http.ResponseWriter, code int, status string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": status})
}
