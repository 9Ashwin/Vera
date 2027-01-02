package server

import (
	"net/http"
	"time"

	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/handlers"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/redis/go-redis/v9"
)

// Dependencies groups HTTP handlers and middleware dependencies mounted onto the pure API router.
type Dependencies struct {
	Health                     *handlers.HealthHandler
	Auth                       *handlers.AuthHandler
	Chat                       *handlers.ChatHandler
	Approvals                  *handlers.ApprovalHandler
	Handoff                    *handlers.HandoffHandler
	Knowledge                  *handlers.KnowledgeHandler
	Metrics                    *handlers.MetricsHandler
	DeskOps                    *handlers.DeskOpsHandler
	EvalStudio                 *handlers.EvalStudioHandler
	WorkspaceSuite             *handlers.WorkspaceSuiteHandler
	OpsPro                     *handlers.OpsProHandler
	RuntimeDesk                *handlers.RuntimeDeskHandler
	ContextDebug               *handlers.ContextDebugHandler
	EmbedChannels              *handlers.EmbedChannelHandler
	Storefront                 *handlers.StorefrontHandler
	ADKHandler                 http.Handler
	A2AHandler                 http.Handler
	AgentCardHandler           http.Handler
	AuthService                *auth.Service
	Redis                      *redis.Client
	PublicRateLimit            int64
	PublicRateWindow           time.Duration
	SandboxRateLimitHour       int64
	SandboxRateLimitDay        int64
	VisitorMsgRateLimitMin     int64
	VisitorMsgRateLimitDay     int64
	VisitorUploadRateLimitHour int64
}

// NewRouter creates the decoupled chi API router for Vera (no embedded SPA).
func NewRouter(deps Dependencies) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.Recoverer)
	r.Use(corsMiddleware)

	r.Get("/healthz", deps.Health.Healthz)
	r.Get("/readyz", deps.Health.Readyz)

	// Public A2A agent discovery card (/.well-known/agent-card.json).
	if deps.AgentCardHandler != nil {
		r.Method(http.MethodGet, "/.well-known/agent-card.json", deps.AgentCardHandler)
	}

	// Canonical Embed Widget SDK script for external websites.
	if deps.WorkspaceSuite != nil {
		r.Get("/vera-widget.js", deps.WorkspaceSuite.ServeWidgetJS)
	}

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
		r.Get("/auth/config", deps.Auth.PublicAuthConfig)
		r.Post("/auth/login", deps.Auth.Login)
		r.Post("/auth/refresh", deps.Auth.Refresh)
		r.Post("/auth/logout", deps.Auth.Logout)
		r.Get("/auth/invitations/{token}", deps.Auth.PreviewInvitation)
		r.Post("/auth/sso/ticket", deps.Auth.IssueSSOTicket)
		r.Group(func(r chi.Router) {
			r.Use(auth.RateLimitPublic(deps.Redis, "sso_exchange", publicLimit, publicWindow))
			r.Post("/auth/sso/exchange", deps.Auth.ExchangeSSOTicket)
		})

		// Dedicated strict rate-limited sandbox provisioning (hourly + daily windows per IP)
		r.Group(func(r chi.Router) {
			if deps.SandboxRateLimitHour > 0 {
				r.Use(auth.RateLimitPublic(deps.Redis, "sandbox_hour", deps.SandboxRateLimitHour, time.Hour))
			}
			if deps.SandboxRateLimitDay > 0 {
				r.Use(auth.RateLimitPublic(deps.Redis, "sandbox_day", deps.SandboxRateLimitDay, 24*time.Hour))
			}
			r.Post("/auth/sandbox", deps.Auth.CreateSandbox)
		})

		// Public visitor token & invite redemption rate-limited group
		r.Group(func(r chi.Router) {
			r.Use(auth.RateLimitPublic(deps.Redis, "visitor_token", publicLimit, publicWindow))
			r.Post("/visitor/token", deps.Auth.IssueVisitorToken)
			r.Post("/auth/invitations/{token}/accept", deps.Auth.AcceptInvitation)
		})
		r.Get("/visitor/demos", deps.Auth.ListDemoBuyers)

		if deps.Storefront != nil {
			r.Get("/storefront/catalog", deps.Storefront.ListCatalog)
			r.Group(func(r chi.Router) {
				r.Use(auth.RateLimitPublic(deps.Redis, "storefront_auth", publicLimit, publicWindow))
				r.Post("/storefront/auth/guest", deps.Storefront.AuthGuest)
				r.Post("/storefront/auth/register", deps.Storefront.Register)
				r.Post("/storefront/auth/login", deps.Storefront.Login)
			})
			r.Group(func(r chi.Router) {
				r.Use(deps.AuthService.AuthenticateVisitor)
				r.Get("/storefront/orders", deps.Storefront.ListOrders)
				r.Post("/storefront/orders", deps.Storefront.CheckoutOrder)
				r.Get("/storefront/orders/{id}/shipping", deps.Storefront.GetShipping)
				r.Post("/storefront/orders/{id}/advance", deps.Storefront.AdvanceOrder)
				r.Patch("/storefront/profile/address", deps.Storefront.UpdateProfileAddress)
			})
		}

		if deps.WorkspaceSuite != nil {
			r.Get("/public/widget-config", deps.WorkspaceSuite.GetPublicWidgetConfig)
			r.Get("/attachments/{id}", deps.WorkspaceSuite.ServeAttachment)
			r.Get("/channels/{id}/webhook", deps.WorkspaceSuite.HandleChannelWebhook)
			r.Post("/channels/{id}/webhook", deps.WorkspaceSuite.HandleChannelWebhook)
		}
		if deps.EmbedChannels != nil {
			r.Get("/embed-frame-policy", deps.EmbedChannels.FramePolicy)
			r.Route("/embed/{channelId}", func(r chi.Router) {
				r.Use(deps.EmbedChannels.EmbedAuth)
				r.Post("/exchange", deps.EmbedChannels.ExchangeSessionToken)
				r.Get("/config", deps.EmbedChannels.GetConfig)
				r.Post("/sessions", deps.EmbedChannels.CreateSession)
				r.Post("/sessions/{convId}/verify", deps.EmbedChannels.VerifySession)
				r.Get("/sessions/{convId}/messages", deps.EmbedChannels.ListMessages)
				r.Post("/sessions/{convId}/messages", deps.EmbedChannels.SendMessage)
				r.Post("/sessions/{convId}/handoff", deps.EmbedChannels.RequestHandoff)
			})
		}

		// Visitor-authenticated routes
		r.Route("/visitor", func(r chi.Router) {
			r.Use(deps.AuthService.AuthenticateVisitor)
			r.Group(func(r chi.Router) {
				if deps.VisitorMsgRateLimitMin > 0 {
					r.Use(auth.RateLimitPublic(deps.Redis, "visitor_conv_min", max(deps.VisitorMsgRateLimitMin, 30), time.Minute))
				}
				r.Post("/conversations", deps.Chat.CreateVisitorConversation)
			})
			r.Get("/conversations", deps.Chat.ListVisitorConversations)
			r.Get("/conversations/{id}/messages", deps.Chat.ListVisitorMessages)
			r.Group(func(r chi.Router) {
				if deps.VisitorMsgRateLimitMin > 0 {
					r.Use(auth.RateLimitPublic(deps.Redis, "visitor_msg_min", deps.VisitorMsgRateLimitMin, time.Minute))
				}
				if deps.VisitorMsgRateLimitDay > 0 {
					r.Use(auth.RateLimitPublic(deps.Redis, "visitor_msg_day", deps.VisitorMsgRateLimitDay, 24*time.Hour))
				}
				r.Post("/conversations/{id}/messages", deps.Chat.SendVisitorMessage)
			})
			r.Get("/conversations/{id}/stream/resume", deps.Chat.ResumeVisitorStream)
			r.Post("/conversations/{id}/cancel", deps.Chat.CancelActiveRun)
			r.Post("/conversations/{id}/request-human", deps.Chat.RequestHumanHandoff)
			r.Post("/conversations/{id}/messages/{messageId}/feedback", deps.DeskOps.SubmitMessageFeedback)
			r.Get("/conversations/{id}/events", deps.Handoff.StreamVisitorEvents)
			r.Get("/conversations/{id}/approvals", deps.Approvals.ListVisitorApprovals)
			r.Get("/conversations/{id}/csat", deps.Handoff.GetCSAT)
			r.Post("/conversations/{id}/csat", deps.Handoff.SubmitCSAT)
			r.Post("/approvals/{id}/decide", deps.Approvals.DecideVisitorConfirmation)
			r.Get("/orders", deps.DeskOps.ListVisitorOrders)
			r.Get("/proactive-prompts", deps.DeskOps.GetProactivePrompts)
			if deps.WorkspaceSuite != nil {
				r.Group(func(r chi.Router) {
					if deps.VisitorUploadRateLimitHour > 0 {
						r.Use(auth.RateLimitPublic(deps.Redis, "visitor_upload_hr", deps.VisitorUploadRateLimitHour, time.Hour))
					}
					r.Post("/attachments", deps.WorkspaceSuite.UploadVisitorAttachment)
				})
			}
			if deps.OpsPro != nil {
				r.Get("/conversations/{id}/queue-status", deps.OpsPro.GetVisitorQueueStatus)
				r.Post("/conversations/{id}/leave-message", deps.OpsPro.CreateOfflineLeaveMessage)
				r.Post("/conversations/{id}/clear-context", deps.OpsPro.ClearConversationContext)
				r.Post("/activities", deps.OpsPro.TrackVisitorActivity)
			}
		})

		// Operator / API Key authenticated routes
		r.Group(func(r chi.Router) {
			r.Use(deps.AuthService.AuthenticateDesk)
			r.Get("/auth/me", deps.Auth.Me)

			// Auth-gated ADK-Go v2 REST API & AppInfo surface (/api/v1/adk/*).
			if deps.ADKHandler != nil {
				strippedADK := http.StripPrefix("/api/v1/adk", deps.ADKHandler)
				r.Handle("/adk", strippedADK)
				r.Handle("/adk/*", strippedADK)
			}

			// Auth-gated A2A JSON-RPC surface (/api/v1/a2a/*).
			if deps.A2AHandler != nil {
				strippedA2A := http.StripPrefix("/api/v1/a2a", deps.A2AHandler)
				r.Handle("/a2a", strippedA2A)
				r.Handle("/a2a/*", strippedA2A)
			}

			r.Route("/desk", func(r chi.Router) {
				r.Get("/events", deps.Handoff.StreamDeskEvents)
				r.Get("/conversations", deps.Chat.ListDeskConversations)
				r.Get("/conversations/{id}", deps.Chat.GetDeskConversation)
				r.Get("/conversations/{id}/crm", deps.DeskOps.GetConversationCRM)
				if deps.ContextDebug != nil {
					r.Get("/conversations/{id}/context-debug", deps.ContextDebug.GetConversationContext)
				}
				r.Get("/conversations/{id}/tool-executions", deps.Approvals.ListDeskToolExecutions)
				r.Get("/approvals", deps.Approvals.ListDeskApprovals)
				r.Get("/handoffs", deps.Handoff.ListDeskHandoffs)
				r.Get("/tickets", deps.DeskOps.ListTickets)
				r.Get("/tickets/{id}", deps.DeskOps.GetTicket)
				r.Get("/feedback", deps.DeskOps.ListFeedback)
				r.Get("/fallback-rules", deps.DeskOps.ListFallbackRules)
				r.Get("/operators", deps.DeskOps.ListOperators)
				r.Get("/members", deps.Auth.ListMembers)
				r.Post("/profile/password", deps.Auth.ChangeOwnPassword)
				r.Get("/knowledge", deps.Knowledge.ListDocs)
				r.Get("/knowledge/search", deps.Knowledge.SearchDocs)
				r.Post("/knowledge/search", deps.Knowledge.SearchDocsWithStrategy)
				if deps.Knowledge != nil {
					r.Get("/knowledge/retrieval-status", deps.Knowledge.GetRetrievalStatus)
				}
				r.Get("/knowledge/{id}/chunks", deps.Knowledge.ListChunks)
				r.Get("/knowledge/{id}/revisions", deps.Knowledge.ListRevisions)
				r.Get("/skills", deps.Knowledge.ListSkills)
				r.Get("/metrics", deps.Metrics.GetDeskMetrics)
				r.Get("/evals/datasets", deps.EvalStudio.ListDatasets)
				r.Get("/evals/datasets/{id}/cases", deps.EvalStudio.ListCases)
				r.Get("/evals/runs", deps.EvalStudio.ListRuns)
				r.Get("/evals/runs/{id}", deps.EvalStudio.GetRun)
				r.Get("/evals/compare", deps.EvalStudio.CompareRuns)
				r.Get("/evals/rsi/cycles", deps.EvalStudio.ListRSICycles)
				r.Get("/evals/rsi/revisions", deps.EvalStudio.ListRSIRevisions)
				r.Get("/evals/optimizations", deps.EvalStudio.ListPromptOptimizations)
				r.Get("/evals/optimizations/{id}/ab-report", deps.EvalStudio.GetPromptOnlineABReport)
				r.Get("/evals/judge", deps.EvalStudio.ListJudgeInvestigations)
				r.Get("/evals/judge/{id}", deps.EvalStudio.GetJudgeInvestigation)

				if deps.WorkspaceSuite != nil {
					r.Get("/settings", deps.WorkspaceSuite.GetSettings)
					r.Get("/channels", deps.WorkspaceSuite.ListChannels)
					r.Get("/automations", deps.WorkspaceSuite.ListAutomations)
					r.Get("/workspaces", deps.WorkspaceSuite.ListWorkspaces)
					r.Post("/workspaces/{id}/switch", deps.WorkspaceSuite.SwitchWorkspace)
					r.Get("/profile", deps.WorkspaceSuite.GetOperatorProfile)
					r.Patch("/profile", deps.WorkspaceSuite.UpdateOperatorProfile)
					r.Post("/profile/avatar", deps.WorkspaceSuite.UploadDeskAvatar)
					r.Post("/attachments", deps.WorkspaceSuite.UploadDeskAttachment)
				}
				if deps.OpsPro != nil {
					r.Get("/conversations/{id}/insights", deps.OpsPro.GetConversationInsights)
					r.Get("/skill-groups", deps.OpsPro.ListSkillGroups)
					r.Get("/qa/reports", deps.OpsPro.ListQAReports)
					r.Get("/knowledge/mining", deps.OpsPro.ListKnowledgeMining)
					r.Get("/api-tool-groups", deps.OpsPro.ListAPIToolGroups)
					r.Get("/agent-profiles", deps.OpsPro.ListAgentProfiles)
					r.Get("/workspace-skills", deps.OpsPro.ListWorkspaceSkills)
					r.Get("/canned-responses", deps.OpsPro.ListCannedResponses)
					r.Get("/macros", deps.OpsPro.ListMacros)
				}
				if deps.RuntimeDesk != nil {
					r.Get("/models/catalog", deps.RuntimeDesk.GetModelCatalog)
					r.Get("/channels/outbox", deps.RuntimeDesk.ListChannelOutbox)
					r.Get("/runtime/faults", deps.RuntimeDesk.GetFaultSettings)
					r.Get("/runtime/faults/scenarios", deps.RuntimeDesk.ListFaultScenarios)
					r.Get("/runtime/policies", deps.RuntimeDesk.ListPolicyPacks)
				}
				if deps.EmbedChannels != nil {
					r.Get("/embed-channels", deps.EmbedChannels.List)
					r.Get("/embed-channels/{channelId}", deps.EmbedChannels.Get)
					r.Post("/embed-channels/{channelId}/preview-token", deps.EmbedChannels.PreviewToken)
				}

				// Operator+ routes (operator, admin, owner)
				r.Group(func(r chi.Router) {
					r.Use(auth.RequireMinRole(auth.RoleOperator))
					r.Post("/approvals/{id}/decide", deps.Approvals.DecideOperatorApproval)
					r.Post("/approvals/{id}/retry-execution", deps.Approvals.RetryOperatorApprovalExecution)
					r.Post("/conversations/{id}/claim", deps.Handoff.ClaimConversation)
					r.Post("/conversations/{id}/reply", deps.Handoff.OperatorReply)
					r.Post("/conversations/{id}/assist", deps.DeskOps.GenerateCopilotAssist)
					r.Post("/conversations/{id}/crm/reveal", deps.DeskOps.RevealCRMPII)
					r.Post("/conversations/{id}/return-to-ai", deps.Handoff.ReturnToAI)
					r.Post("/conversations/{id}/resolve", deps.Handoff.ResolveConversation)
					r.Post("/tickets", deps.DeskOps.CreateTicket)
					r.Post("/tickets/{id}/claim", deps.DeskOps.ClaimTicket)
					r.Post("/tickets/{id}/transfer", deps.DeskOps.TransferTicket)
					r.Post("/tickets/{id}/reply", deps.DeskOps.ReplyTicket)
					r.Post("/tickets/{id}/status", deps.DeskOps.UpdateTicketStatus)
					r.Post("/tickets/{id}/urge", deps.DeskOps.UrgeTicket)
					r.Patch("/feedback/{id}", deps.DeskOps.UpdateFeedbackStatus)
					r.Post("/feedback/{id}/promote-eval", deps.EvalStudio.PromoteFeedback)
					r.Post("/evals/datasets", deps.EvalStudio.CreateDataset)
					r.Post("/evals/datasets/{id}/cases", deps.EvalStudio.CreateCase)
					r.Delete("/evals/cases/{id}", deps.EvalStudio.DeleteCase)
					r.Post("/evals/runs", deps.EvalStudio.RunExperiment)
					r.Post("/evals/replay", deps.EvalStudio.ReplayConversation)
					r.Post("/evals/calibrate", deps.EvalStudio.RunCalibration)
					r.Post("/evals/redteam", deps.EvalStudio.RunRedTeam)
					r.Post("/evals/rsi/cycles", deps.EvalStudio.RunRSICycle)
					r.Post("/evals/rsi/revisions/{id}/rollback", deps.EvalStudio.RollbackRSIRevision)
					r.Post("/evals/optimizations", deps.EvalStudio.OptimizePrompt)
					r.Post("/evals/optimizations/{id}/review", deps.EvalStudio.ReviewPromptOptimization)
					r.Post("/evals/optimizations/{id}/promote", deps.EvalStudio.PromotePromptOptimization)
					r.Post("/evals/optimizations/{id}/rollback", deps.EvalStudio.RollbackPromptOptimization)
					r.Post("/evals/optimizations/{id}/start-ab", deps.EvalStudio.StartPromptOnlineAB)
					r.Post("/evals/optimizations/{id}/stop-ab", deps.EvalStudio.StopPromptOnlineAB)
					r.Post("/evals/judge", deps.EvalStudio.RunJudgeInvestigation)
					if deps.WorkspaceSuite != nil {
						r.Post("/automations/{id}/run", deps.WorkspaceSuite.RunAutomationNow)
					}
					if deps.OpsPro != nil {
						r.Patch("/conversations/{id}/skill-group", deps.OpsPro.AssignSkillGroup)
						r.Post("/qa/conversations/{id}/inspect", deps.OpsPro.InspectConversationQA)
						r.Post("/qa/reports/{id}/review", deps.OpsPro.MarkQAReviewed)
						r.Post("/knowledge/mining/{id}/adopt", deps.OpsPro.AdoptMiningItem)
						r.Post("/knowledge/mining/{id}/ignore", deps.OpsPro.IgnoreMiningItem)
						r.Post("/canned-responses", deps.OpsPro.UpsertCannedResponse)
						r.Delete("/canned-responses/{id}", deps.OpsPro.DeleteCannedResponse)
						r.Post("/macros", deps.OpsPro.UpsertMacro)
						r.Delete("/macros/{id}", deps.OpsPro.DeleteMacro)
						r.Post("/conversations/{id}/macros/{macroId}/execute", deps.OpsPro.ExecuteMacro)
						r.Post("/conversations/{id}/snooze", deps.OpsPro.SnoozeConversation)
						r.Post("/conversations/{id}/clear-context", deps.OpsPro.ClearConversationContext)
						r.Patch("/profile/capacity", deps.OpsPro.UpdateOperatorCapacity)
						r.Post("/acd/drain", deps.OpsPro.DrainACDQueue)
					}
					if deps.RuntimeDesk != nil {
						r.Post("/channels/outbox/{id}/retry", deps.RuntimeDesk.RetryChannelOutbox)
						r.Patch("/runtime/faults/{faultType}", deps.RuntimeDesk.UpdateFaultRule)
						r.Post("/runtime/faults/{faultType}/reset", deps.RuntimeDesk.ResetFaultRule)
						r.Post("/runtime/faults/scenarios/{id}/apply", deps.RuntimeDesk.ApplyFaultScenario)
						r.Post("/runtime/faults/scenarios/{id}/reset", deps.RuntimeDesk.ResetFaultScenario)
						r.Post("/runtime/policies/evaluate", deps.RuntimeDesk.EvaluatePolicyPack)
					}
				})

				// Admin+ routes (admin, owner)
				r.Group(func(r chi.Router) {
					r.Use(auth.RequireMinRole(auth.RoleAdmin))
					r.Post("/knowledge", deps.Knowledge.UpsertDoc)
					r.Post("/knowledge/upload", deps.Knowledge.UploadDoc)
					r.Post("/knowledge/import-url", deps.Knowledge.ImportURL)
					r.Post("/knowledge/reindex", deps.Knowledge.ReindexDocs)
					r.Patch("/knowledge/chunks/{chunkId}", deps.Knowledge.UpdateChunk)
					r.Post("/knowledge/{id}/revisions/{revId}/rollback", deps.Knowledge.RollbackRevision)
					r.Delete("/knowledge/{id}", deps.Knowledge.DeleteDoc)
					r.Post("/fallback-rules", deps.DeskOps.UpsertFallbackRule)
					r.Patch("/fallback-rules/{id}", deps.DeskOps.ToggleFallbackRule)
					r.Get("/audit-logs", deps.Auth.ListAuditLogs)
					r.Post("/members", deps.Auth.CreateMember)
					r.Patch("/members/{id}/role", deps.Auth.UpdateMemberRole)
					r.Patch("/members/{id}/status", deps.Auth.UpdateMemberStatus)
					r.Post("/members/{id}/reset-password", deps.Auth.ResetMemberPassword)
					r.Delete("/members/{id}", deps.Auth.RemoveMember)
					r.Get("/invitations", deps.Auth.ListInvitations)
					r.Post("/invitations", deps.Auth.CreateInvitation)
					r.Delete("/invitations/{id}", deps.Auth.RevokeInvitation)
					if deps.WorkspaceSuite != nil {
						r.Put("/settings", deps.WorkspaceSuite.UpdateSettings)
						r.Post("/settings/test-model", deps.WorkspaceSuite.TestModelConnection)
						r.Post("/settings/test-tool", deps.WorkspaceSuite.TestToolServer)
						r.Post("/channels", deps.WorkspaceSuite.CreateChannel)
						r.Patch("/channels/{id}", deps.WorkspaceSuite.UpdateChannel)
						r.Delete("/channels/{id}", deps.WorkspaceSuite.DeleteChannel)
						r.Post("/channels/{id}/test-approval-notify", deps.WorkspaceSuite.TestChannelApprovalNotify)
						r.Post("/automations", deps.WorkspaceSuite.CreateAutomationRule)
						r.Patch("/automations/{id}", deps.WorkspaceSuite.ToggleAutomation)
						r.Post("/workspaces", deps.WorkspaceSuite.CreateWorkspace)
					}
					if deps.OpsPro != nil {
						r.Post("/api-tool-groups", deps.OpsPro.UpsertAPIToolGroup)
						r.Delete("/api-tool-groups/{id}", deps.OpsPro.DeleteAPIToolGroup)
						r.Post("/api-tool-groups/{id}/test", deps.OpsPro.TestAPITool)
						r.Post("/agent-profiles", deps.OpsPro.UpsertAgentProfile)
						r.Delete("/agent-profiles/{id}", deps.OpsPro.DeleteAgentProfile)
						r.Post("/workspace-skills", deps.OpsPro.UpsertWorkspaceSkill)
						r.Delete("/workspace-skills/{id}", deps.OpsPro.DeleteWorkspaceSkill)
						r.Put("/skill-groups/{slug}", deps.OpsPro.UpsertSkillGroup)
					}
					if deps.EmbedChannels != nil {
						r.Post("/embed-channels", deps.EmbedChannels.Create)
						r.Put("/embed-channels/{channelId}", deps.EmbedChannels.Update)
						r.Delete("/embed-channels/{channelId}", deps.EmbedChannels.Delete)
						r.Post("/embed-channels/{channelId}/rotate-token", deps.EmbedChannels.RotateToken)
					}
				})

				// Owner-only routes (workspace API keys & high-privilege governance)
				r.Group(func(r chi.Router) {
					r.Use(auth.RequireMinRole(auth.RoleOwner))
					r.Post("/api-keys", deps.Auth.CreateAPIKey)
					r.Get("/api-keys", deps.Auth.ListAPIKeys)
					r.Delete("/api-keys/{id}", deps.Auth.RevokeAPIKey)
				})
			})
		})
	})

	return r
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-API-Key, X-Visitor-Token, X-Channel-Secret, X-Embed-Session, X-Embed-Visitor, X-SSO-Secret")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
