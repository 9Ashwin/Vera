package server

import (
	"net/http"
	"time"

	"github.com/9Ashwin/relaydesk/internal/auth"
	"github.com/9Ashwin/relaydesk/internal/handlers"
	"github.com/9Ashwin/relaydesk/web"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/redis/go-redis/v9"
)

// Dependencies groups HTTP handlers and middleware dependencies mounted onto the root router.
type Dependencies struct {
	Health           *handlers.HealthHandler
	Auth             *handlers.AuthHandler
	Chat             *handlers.ChatHandler
	Approvals        *handlers.ApprovalHandler
	Handoff          *handlers.HandoffHandler
	Knowledge        *handlers.KnowledgeHandler
	Metrics          *handlers.MetricsHandler
	OpsPhase2        *handlers.OpsPhase2Handler
	EvalStudio       *handlers.EvalStudioHandler
	AuthService      *auth.Service
	Redis            *redis.Client
	PublicRateLimit  int64
	PublicRateWindow time.Duration
	ServeEmbeddedSPA bool
}

// NewRouter creates the configured chi router for RelayDesk.
func NewRouter(deps Dependencies) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(corsMiddleware)

	r.Get("/healthz", deps.Health.Healthz)
	r.Get("/readyz", deps.Health.Readyz)

	publicLimit := deps.PublicRateLimit
	if publicLimit <= 0 {
		publicLimit = 120
	}
	publicWindow := deps.PublicRateWindow
	if publicWindow <= 0 {
		publicWindow = time.Minute
	}

	r.Route("/api/v1", func(r chi.Router) {
		// Public auth endpoints
		r.Post("/auth/login", deps.Auth.Login)
		r.Post("/auth/refresh", deps.Auth.Refresh)
		r.Post("/auth/logout", deps.Auth.Logout)

		// Public visitor token & demo buyer listing (rate-limited via Redis)
		r.Group(func(r chi.Router) {
			r.Use(auth.RateLimitPublic(deps.Redis, "visitor_token", publicLimit, publicWindow))
			r.Post("/visitor/token", deps.Auth.IssueVisitorToken)
		})
		r.Get("/visitor/demos", deps.Auth.ListDemoBuyers)

		// Visitor-authenticated routes
		r.Route("/visitor", func(r chi.Router) {
			r.Use(deps.AuthService.AuthenticateVisitor)
			r.Post("/conversations", deps.Chat.CreateVisitorConversation)
			r.Get("/conversations", deps.Chat.ListVisitorConversations)
			r.Get("/conversations/{id}/messages", deps.Chat.ListVisitorMessages)
			r.Post("/conversations/{id}/messages", deps.Chat.SendVisitorMessage)
			r.Post("/conversations/{id}/messages/{messageId}/feedback", deps.OpsPhase2.SubmitMessageFeedback)
			r.Get("/conversations/{id}/events", deps.Handoff.StreamVisitorEvents)
			r.Get("/conversations/{id}/approvals", deps.Approvals.ListVisitorApprovals)
			r.Post("/conversations/{id}/csat", deps.Handoff.SubmitCSAT)
			r.Post("/approvals/{id}/decide", deps.Approvals.DecideVisitorConfirmation)
			r.Get("/orders", deps.OpsPhase2.ListVisitorOrders)
			r.Get("/proactive-prompts", deps.OpsPhase2.GetProactivePrompts)
		})

		// Operator / API Key authenticated routes
		r.Group(func(r chi.Router) {
			r.Use(deps.AuthService.AuthenticateDesk)
			r.Get("/auth/me", deps.Auth.Me)

			r.Route("/desk", func(r chi.Router) {
				r.Get("/events", deps.Handoff.StreamDeskEvents)
				r.Get("/conversations", deps.Chat.ListDeskConversations)
				r.Get("/conversations/{id}", deps.Chat.GetDeskConversation)
				r.Get("/conversations/{id}/crm", deps.OpsPhase2.GetConversationCRM)
				r.Get("/conversations/{id}/tool-executions", deps.Approvals.ListDeskToolExecutions)
				r.Get("/approvals", deps.Approvals.ListDeskApprovals)
				r.Get("/handoffs", deps.Handoff.ListDeskHandoffs)
				r.Get("/tickets", deps.OpsPhase2.ListTickets)
				r.Get("/tickets/{id}", deps.OpsPhase2.GetTicket)
				r.Get("/feedback", deps.OpsPhase2.ListFeedback)
				r.Get("/fallback-rules", deps.OpsPhase2.ListFallbackRules)
				r.Get("/operators", deps.OpsPhase2.ListOperators)
				r.Get("/knowledge", deps.Knowledge.ListDocs)
				r.Get("/knowledge/search", deps.Knowledge.SearchDocs)
				r.Get("/skills", deps.Knowledge.ListSkills)
				r.Get("/metrics", deps.Metrics.GetDeskMetrics)
				r.Get("/evals/datasets", deps.EvalStudio.ListDatasets)
				r.Get("/evals/datasets/{id}/cases", deps.EvalStudio.ListCases)
				r.Get("/evals/runs", deps.EvalStudio.ListRuns)
				r.Get("/evals/runs/{id}", deps.EvalStudio.GetRun)
				r.Get("/evals/compare", deps.EvalStudio.CompareRuns)

				r.Group(func(r chi.Router) {
					r.Use(auth.RequireRoles(auth.RoleAdmin, auth.RoleOperator))
					r.Post("/approvals/{id}/decide", deps.Approvals.DecideOperatorApproval)
					r.Post("/conversations/{id}/claim", deps.Handoff.ClaimConversation)
					r.Post("/conversations/{id}/reply", deps.Handoff.OperatorReply)
					r.Post("/conversations/{id}/assist", deps.OpsPhase2.GenerateCopilotAssist)
					r.Post("/conversations/{id}/return-to-ai", deps.Handoff.ReturnToAI)
					r.Post("/conversations/{id}/resolve", deps.Handoff.ResolveConversation)
					r.Post("/tickets", deps.OpsPhase2.CreateTicket)
					r.Post("/tickets/{id}/claim", deps.OpsPhase2.ClaimTicket)
					r.Post("/tickets/{id}/transfer", deps.OpsPhase2.TransferTicket)
					r.Post("/tickets/{id}/reply", deps.OpsPhase2.ReplyTicket)
					r.Post("/tickets/{id}/status", deps.OpsPhase2.UpdateTicketStatus)
					r.Post("/tickets/{id}/urge", deps.OpsPhase2.UrgeTicket)
					r.Patch("/feedback/{id}", deps.OpsPhase2.UpdateFeedbackStatus)
					r.Post("/feedback/{id}/promote-eval", deps.EvalStudio.PromoteFeedback)
					r.Post("/evals/datasets", deps.EvalStudio.CreateDataset)
					r.Post("/evals/datasets/{id}/cases", deps.EvalStudio.CreateCase)
					r.Delete("/evals/cases/{id}", deps.EvalStudio.DeleteCase)
					r.Post("/evals/runs", deps.EvalStudio.RunExperiment)
				})

				// Admin-only routes
				r.Group(func(r chi.Router) {
					r.Use(auth.RequireRoles(auth.RoleAdmin))
					r.Post("/knowledge", deps.Knowledge.UpsertDoc)
					r.Delete("/knowledge/{id}", deps.Knowledge.DeleteDoc)
					r.Post("/fallback-rules", deps.OpsPhase2.UpsertFallbackRule)
					r.Patch("/fallback-rules/{id}", deps.OpsPhase2.ToggleFallbackRule)
					r.Post("/api-keys", deps.Auth.CreateAPIKey)
					r.Get("/api-keys", deps.Auth.ListAPIKeys)
					r.Delete("/api-keys/{id}", deps.Auth.RevokeAPIKey)
					r.Get("/audit-logs", deps.Auth.ListAuditLogs)
				})
			})
		})
	})

	// Optional embedded React 19 SPA (disable via SERVE_EMBEDDED_SPA=false for separated frontend deployments).
	if deps.ServeEmbeddedSPA {
		r.Handle("/*", web.SPAHandler())
	}

	return r
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-API-Key, X-Visitor-Token")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
