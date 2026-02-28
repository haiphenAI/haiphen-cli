package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/haiphen/haiphen-cli/internal/config"
	"github.com/haiphen/haiphen-cli/internal/planner"
	"github.com/haiphen/haiphen-cli/internal/report"
	"github.com/haiphen/haiphen-cli/internal/store"
	"github.com/haiphen/haiphen-cli/internal/tui"
	"github.com/haiphen/haiphen-cli/internal/util"
	"github.com/haiphen/haiphen-cli/internal/web"
)

func cmdProspect(cfg *config.Config, st store.Store) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "prospect",
		Short: "Prospect engine — discover, analyze, and outreach",
	}

	cmd.AddCommand(
		cmdProspectList(cfg, st),
		cmdProspectGet(cfg, st),
		cmdProspectAnalyze(cfg, st),
		cmdProspectOutreach(cfg, st),
		cmdProspectSources(cfg, st),
		cmdProspectCrawl(cfg, st),
		cmdProspectSetKey(cfg, st),
		cmdProspectListKeys(cfg, st),
		cmdProspectDeleteKey(cfg, st),
		cmdProspectRules(cfg, st),
		cmdProspectRegressions(cfg, st),
		cmdProspectApprove(cfg, st),
		cmdProspectSend(cfg, st),
		cmdProspectInvestigate(cfg, st),
		cmdProspectInvestigation(cfg, st),
		cmdProspectInvestigations(cfg, st),
		cmdProspectSolve(cfg, st),
		cmdProspectReInvestigate(cfg, st),
		cmdProspectPipeline(cfg, st),
		cmdProspectTarget(cfg, st),
		cmdProspectReport(cfg, st),
		cmdProspectMatch(cfg, st),
		cmdProspectPlan(cfg, st),
		cmdProspectFeedback(cfg, st),
		cmdProspectImplement(cfg, st),
	)
	return cmd
}

// ---- prospect list ----

func cmdProspectList(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		asJSON     bool
		status     string
		source     string
		severity   string
		signalType string
		limit      int
	)

	cmd := &cobra.Command{
		Use:         "list",
		Short:       "List prospect leads with optional filters",
		Annotations: map[string]string{"tier": "free", "gate": "prospect"},
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			params := url.Values{}
			if status != "" {
				params.Set("status", status)
			}
			if source != "" {
				params.Set("source", source)
			}
			if severity != "" {
				params.Set("severity", severity)
			}
			if signalType != "" {
				params.Set("signal_type", signalType)
			}
			if limit > 0 {
				params.Set("limit", fmt.Sprintf("%d", limit))
			}

			path := "/v1/prospect/leads"
			if len(params) > 0 {
				path += "?" + params.Encode()
			}

			data, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin, path, token)
			if err != nil {
				return err
			}

			printOrJSON(data, asJSON, func(b []byte) {
				var out struct {
					Items []struct {
						LeadID              string  `json:"lead_id"`
						EntityName          string  `json:"entity_name"`
						EntityType          string  `json:"entity_type"`
						VulnerabilityID     string  `json:"vulnerability_id"`
						Severity            string  `json:"severity"`
						CvssScore           float64 `json:"cvss_score"`
						ImpactScore         float64 `json:"impact_score"`
						SignalType          string  `json:"signal_type"`
						Status              string  `json:"status"`
						InvestigationStatus string  `json:"investigation_status"`
						SourceID            string  `json:"source_id"`
						CreatedAt           string  `json:"created_at"`
					} `json:"items"`
				}
				if json.Unmarshal(b, &out) == nil {
					fmt.Printf("%-10s %-12s %-8s %-20s %-18s %-6s %-10s %-14s %s\n",
						"SEVERITY", "SIGNAL", "SOURCE", "ENTITY", "SIGNAL ID", "SCORE", "STATUS", "INVESTIGATED", "CREATED")
					fmt.Println(strings.Repeat("-", 120))
					for _, item := range out.Items {
						name := item.EntityName
						if len(name) > 20 {
							name = name[:17] + "..."
						}
						sigID := item.VulnerabilityID
						if len(sigID) > 18 {
							sigID = sigID[:15] + "..."
						}
						invStatus := item.InvestigationStatus
						if invStatus == "" {
							invStatus = "-"
						}
						signal := item.SignalType
						if signal == "" {
							signal = "vuln"
						}
						// Show CVSS for vulnerability, impact_score for others
						score := item.CvssScore
						if item.SignalType != "" && item.SignalType != "vulnerability" {
							score = item.ImpactScore
						}
						scoreStr := "-"
						if score > 0 {
							scoreStr = fmt.Sprintf("%.1f", score)
						}
						fmt.Printf("%-10s %-12s %-8s %-20s %-18s %-6s %-10s %-14s %s\n",
							item.Severity, signal, item.SourceID, name, sigID, scoreStr, item.Status, invStatus, item.CreatedAt[:10])
					}
					fmt.Printf("\n%d leads\n", len(out.Items))
				}
			})
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().StringVar(&status, "status", "", "Filter by status (new, analyzing, analyzed, etc.)")
	cmd.Flags().StringVar(&source, "source", "", "Filter by source (nvd, osv, github-advisory, shodan, sec-edgar, infra-scan)")
	cmd.Flags().StringVar(&severity, "severity", "", "Filter by severity (critical, high, medium, low)")
	cmd.Flags().StringVar(&signalType, "signal-type", "", "Filter by signal type (vulnerability, regulatory, performance, incident)")
	cmd.Flags().IntVar(&limit, "limit", 0, "Max results")
	return cmd
}

// ---- prospect get ----

func cmdProspectGet(cfg *config.Config, st store.Store) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:         "get <lead_id>",
		Short:       "Get full detail for a prospect lead",
		Annotations: map[string]string{"tier": "free", "gate": "prospect"},
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			path := "/v1/prospect/leads/" + args[0]
			data, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin, path, token)
			if err != nil {
				return err
			}

			printOrJSON(data, asJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// ---- prospect analyze ----

func cmdProspectAnalyze(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		asJSON  bool
		service string
	)

	cmd := &cobra.Command{
		Use:         "analyze <lead_id>",
		Short:       "Trigger Haiphen analysis on a prospect lead",
		Long:        "Trigger Haiphen analysis on a prospect lead\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		Annotations: map[string]string{"tier": "pro", "audit": "1", "gate": "prospect"},
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			body := map[string]string{}
			if service != "" {
				body["service"] = service
			}

			path := "/v1/prospect/leads/" + args[0] + "/analyze"
			data, err := util.ServicePost(cmd.Context(), cfg.APIOrigin, path, token, body)
			if err != nil {
				return err
			}

			printOrJSON(data, asJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().StringVar(&service, "service", "", "Specific service to run (secure, network, graph, risk, causal, supply)")
	return cmd
}

// ---- prospect outreach ----

func cmdProspectOutreach(cfg *config.Config, st store.Store) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:         "outreach <lead_id>",
		Short:       "Draft infrastructure advisory outreach for a lead",
		Long:        "Draft infrastructure advisory outreach for a lead\n\nRequires: Admin access",
		Annotations: map[string]string{"tier": "admin", "audit": "1", "gate": "prospect"},
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			path := "/v1/prospect/leads/" + args[0] + "/outreach"
			data, err := util.ServicePost(cmd.Context(), cfg.APIOrigin, path, token, nil)
			if err != nil {
				return err
			}

			printOrJSON(data, asJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// ---- prospect sources ----

func cmdProspectSources(cfg *config.Config, st store.Store) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:         "sources",
		Short:       "List crawl sources and their stats",
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			data, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin, "/v1/prospect/sources", token)
			if err != nil {
				return err
			}

			printOrJSON(data, asJSON, func(b []byte) {
				var out struct {
					Items []struct {
						SourceID      string `json:"source_id"`
						Name          string `json:"name"`
						Enabled       int    `json:"enabled"`
						LastCrawledAt string `json:"last_crawled_at"`
						RateLimitRPM  int    `json:"rate_limit_rpm"`
					} `json:"items"`
				}
				if json.Unmarshal(b, &out) == nil {
					fmt.Printf("%-18s %-30s %-8s %-8s %s\n",
						"SOURCE", "NAME", "ENABLED", "RPM", "LAST CRAWLED")
					fmt.Println(strings.Repeat("-", 80))
					for _, s := range out.Items {
						enabled := "yes"
						if s.Enabled == 0 {
							enabled = "no"
						}
						lastCrawled := "never"
						if s.LastCrawledAt != "" {
							lastCrawled = s.LastCrawledAt[:19]
						}
						fmt.Printf("%-18s %-30s %-8s %-8d %s\n",
							s.SourceID, s.Name, enabled, s.RateLimitRPM, lastCrawled)
					}
				}
			})
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// ---- prospect crawl ----

func cmdProspectCrawl(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		asJSON bool
		source string
	)

	cmd := &cobra.Command{
		Use:         "crawl",
		Short:       "Manually trigger a prospect crawl job (admin)",
		Long:        "Manually trigger a prospect crawl job (admin)\n\nRequires: Admin access",
		Annotations: map[string]string{"tier": "admin", "audit": "1"},
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			body := map[string]string{}
			if source != "" {
				body["source"] = source
			}

			data, err := util.ServicePost(cmd.Context(), cfg.APIOrigin, "/v1/prospect/crawl", token, body)
			if err != nil {
				return err
			}

			printOrJSON(data, asJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().StringVar(&source, "source", "", "Crawl specific source only")
	return cmd
}

// ---- prospect set-key ----

func cmdProspectSetKey(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		usePrompt bool
		label     string
	)

	cmd := &cobra.Command{
		Use:   "set-key <provider>",
		Short: "Store an API key for a prospect data source (nvd, github, shodan)",
		Long: `Opens your browser to the Haiphen profile credentials page where you can
securely enter your API key. Use --prompt to enter the key directly in the
terminal (input is masked). Keys are never passed as CLI arguments to avoid
leaking them into shell history.

Requires: Admin access`,
		Annotations: map[string]string{"tier": "admin", "audit": "1"},
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			provider := args[0]
			valid := map[string]bool{"nvd": true, "github": true, "shodan": true}
			if !valid[provider] {
				return fmt.Errorf("invalid provider %q; must be one of: nvd, github, shodan", provider)
			}

			// Default: open browser to profile credentials tab
			if !usePrompt {
				profileURL := "https://haiphen.io/#profile/credentials"
				fmt.Printf("Opening browser to manage %s credential...\n", provider)
				if err := util.OpenBrowser(profileURL); err != nil {
					fmt.Printf("Could not open browser: %v\n", err)
					fmt.Println("Falling back to terminal prompt.")
				} else {
					fmt.Println("Enter your API key in the browser form.")
					fmt.Println("Use --prompt to enter it directly in the terminal instead.")
					return nil
				}
			}

			// Secure stdin prompt (--prompt flag or browser fallback)
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			fmt.Printf("Enter %s API key (input hidden): ", provider)
			keyBytes, err := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Println() // newline after hidden input
			if err != nil {
				return fmt.Errorf("failed to read key: %w", err)
			}

			key := strings.TrimSpace(string(keyBytes))
			if key == "" {
				return fmt.Errorf("API key cannot be empty")
			}

			body := map[string]string{"api_key": key}
			if label != "" {
				body["label"] = label
			}

			path := "/v1/prospect/credentials/" + provider
			_, err = util.ServicePut(cmd.Context(), cfg.APIOrigin, path, token, body)
			if err != nil {
				return err
			}

			fmt.Printf("Credential stored for %s\n", provider)
			return nil
		},
	}

	cmd.Flags().BoolVar(&usePrompt, "prompt", false, "Enter key via secure terminal prompt instead of browser")
	cmd.Flags().StringVar(&label, "label", "", "Optional label for this key")
	return cmd
}

// ---- prospect list-keys ----

func cmdProspectListKeys(cfg *config.Config, st store.Store) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:         "list-keys",
		Short:       "List stored prospect API keys (metadata only, no secrets)",
		Long:        "List stored prospect API keys (metadata only, no secrets)\n\nRequires: Admin access",
		Annotations: map[string]string{"tier": "admin"},
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			data, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin, "/v1/prospect/credentials", token)
			if err != nil {
				return err
			}

			printOrJSON(data, asJSON, func(b []byte) {
				var out struct {
					Items []struct {
						Provider  string `json:"provider"`
						Label     string `json:"label"`
						UpdatedAt string `json:"updated_at"`
					} `json:"items"`
				}
				if json.Unmarshal(b, &out) == nil {
					if len(out.Items) == 0 {
						fmt.Println("No stored credentials")
						return
					}
					fmt.Printf("%-12s %-30s %s\n", "PROVIDER", "LABEL", "UPDATED")
					fmt.Println(strings.Repeat("-", 60))
					for _, item := range out.Items {
						lbl := item.Label
						if lbl == "" {
							lbl = "-"
						}
						fmt.Printf("%-12s %-30s %s\n", item.Provider, lbl, item.UpdatedAt[:19])
					}
				}
			})
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// ---- prospect delete-key ----

func cmdProspectDeleteKey(cfg *config.Config, st store.Store) *cobra.Command {
	cmd := &cobra.Command{
		Use:         "delete-key <provider>",
		Short:       "Delete a stored prospect API key (nvd, github, shodan)",
		Long:        "Delete a stored prospect API key (nvd, github, shodan)\n\nRequires: Admin access",
		Annotations: map[string]string{"tier": "admin", "audit": "1"},
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			provider := args[0]
			valid := map[string]bool{"nvd": true, "github": true, "shodan": true}
			if !valid[provider] {
				return fmt.Errorf("invalid provider %q; must be one of: nvd, github, shodan", provider)
			}

			token, err := requireToken(st)
			if err != nil {
				return err
			}

			path := "/v1/prospect/credentials/" + provider
			_, err = util.ServiceDelete(cmd.Context(), cfg.APIOrigin, path, token)
			if err != nil {
				return err
			}

			fmt.Printf("Credential deleted for %s\n", provider)
			return nil
		},
	}

	return cmd
}

// ---- prospect rules ----

func cmdProspectRules(cfg *config.Config, st store.Store) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:         "rules",
		Short:       "List use case rules (ordered by priority)",
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			data, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin, "/v1/prospect/rules", token)
			if err != nil {
				return err
			}

			printOrJSON(data, asJSON, func(b []byte) {
				var out struct {
					Items []struct {
						RuleID       string  `json:"rule_id"`
						Name         string  `json:"name"`
						Priority     int     `json:"priority"`
						Enabled      int     `json:"enabled"`
						MatchKeywords string `json:"match_keywords"`
						ServicesJSON string  `json:"services_json"`
					} `json:"items"`
				}
				if json.Unmarshal(b, &out) == nil {
					fmt.Printf("%-26s %-30s %-6s %-8s %-30s %s\n",
						"RULE ID", "NAME", "PRI", "ENABLED", "KEYWORDS", "SERVICES")
					fmt.Println(strings.Repeat("-", 130))
					for _, r := range out.Items {
						name := r.Name
						if len(name) > 30 {
							name = name[:27] + "..."
						}
						kw := r.MatchKeywords
						if len(kw) > 30 {
							kw = kw[:27] + "..."
						}
						enabled := "yes"
						if r.Enabled == 0 {
							enabled = "no"
						}
						fmt.Printf("%-26s %-30s %-6d %-8s %-30s %s\n",
							r.RuleID, name, r.Priority, enabled, kw, r.ServicesJSON)
					}
					fmt.Printf("\n%d rules\n", len(out.Items))
				}
			})
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// ---- prospect regressions ----

func cmdProspectRegressions(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		asJSON    bool
		dimension string
		minCount  int
		limit     int
	)

	cmd := &cobra.Command{
		Use:         "regressions",
		Short:       "List prospect regressions (entity recurrence + vuln class spread)",
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			params := url.Values{}
			if dimension != "" {
				params.Set("dimension", dimension)
			}
			if minCount > 0 {
				params.Set("min_count", fmt.Sprintf("%d", minCount))
			}
			if limit > 0 {
				params.Set("limit", fmt.Sprintf("%d", limit))
			}

			path := "/v1/prospect/regressions"
			if len(params) > 0 {
				path += "?" + params.Encode()
			}

			data, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin, path, token)
			if err != nil {
				return err
			}

			printOrJSON(data, asJSON, func(b []byte) {
				var out struct {
					Items []struct {
						Dimension      string `json:"dimension"`
						Key            string `json:"key"`
						OccurrenceCount int   `json:"occurrence_count"`
						SeverityTrend  string `json:"severity_trend"`
						FirstSeenAt    string `json:"first_seen_at"`
						LastSeenAt     string `json:"last_seen_at"`
					} `json:"items"`
				}
				if json.Unmarshal(b, &out) == nil {
					fmt.Printf("%-12s %-30s %-6s %-12s %-20s %s\n",
						"DIMENSION", "KEY", "COUNT", "TREND", "FIRST SEEN", "LAST SEEN")
					fmt.Println(strings.Repeat("-", 100))
					for _, r := range out.Items {
						key := r.Key
						if len(key) > 30 {
							key = key[:27] + "..."
						}
						trend := r.SeverityTrend
						if trend == "" {
							trend = "-"
						}
						first := r.FirstSeenAt
						if len(first) > 19 {
							first = first[:19]
						}
						last := r.LastSeenAt
						if len(last) > 19 {
							last = last[:19]
						}
						fmt.Printf("%-12s %-30s %-6d %-12s %-20s %s\n",
							r.Dimension, key, r.OccurrenceCount, trend, first, last)
					}
					fmt.Printf("\n%d regressions\n", len(out.Items))
				}
			})
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().StringVar(&dimension, "dimension", "", "Filter by dimension (entity, vuln_class)")
	cmd.Flags().IntVar(&minCount, "min-count", 0, "Minimum occurrence count")
	cmd.Flags().IntVar(&limit, "limit", 0, "Max results")
	return cmd
}

// ---- prospect approve ----

func cmdProspectApprove(cfg *config.Config, st store.Store) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:         "approve <lead_id>",
		Short:       "Approve an outreach draft for sending",
		Long:        "Approve an outreach draft for sending\n\nRequires: Admin access",
		Annotations: map[string]string{"tier": "admin", "audit": "1"},
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			path := "/v1/prospect/leads/" + args[0] + "/outreach/approve"
			data, err := util.ServicePost(cmd.Context(), cfg.APIOrigin, path, token, nil)
			if err != nil {
				return err
			}

			printOrJSON(data, asJSON, func(b []byte) {
				var out struct {
					OK         bool   `json:"ok"`
					OutreachID string `json:"outreach_id"`
					Status     string `json:"status"`
				}
				if json.Unmarshal(b, &out) == nil && out.OK {
					fmt.Printf("Outreach %s approved for sending\n", out.OutreachID)
				} else {
					printJSON(b)
				}
			})
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// ---- prospect send ----

func cmdProspectSend(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		asJSON         bool
		recipientEmail string
		recipientName  string
	)

	cmd := &cobra.Command{
		Use:         "send <lead_id>",
		Short:       "Send approved outreach email for a lead",
		Long:        "Send approved outreach email for a lead\n\nRequires: Admin access",
		Annotations: map[string]string{"tier": "admin", "audit": "1"},
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			body := map[string]string{}
			if recipientEmail != "" {
				body["recipient_email"] = recipientEmail
			}
			if recipientName != "" {
				body["recipient_name"] = recipientName
			}

			path := "/v1/prospect/leads/" + args[0] + "/outreach/send"
			data, err := util.ServicePost(cmd.Context(), cfg.APIOrigin, path, token, body)
			if err != nil {
				return err
			}

			printOrJSON(data, asJSON, func(b []byte) {
				var out struct {
					OK             bool   `json:"ok"`
					MessageID      string `json:"message_id"`
					OutreachID     string `json:"outreach_id"`
					RecipientEmail string `json:"recipient_email"`
					Status         string `json:"status"`
				}
				if json.Unmarshal(b, &out) == nil && out.OK {
					fmt.Printf("Outreach %s sent to %s (message: %s)\n", out.OutreachID, out.RecipientEmail, out.MessageID)
				} else {
					printJSON(b)
				}
			})
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().StringVar(&recipientEmail, "email", "", "Override recipient email address")
	cmd.Flags().StringVar(&recipientName, "name", "", "Override recipient name")
	return cmd
}

// ---- prospect investigate ----

func cmdProspectInvestigate(cfg *config.Config, st store.Store) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:         "investigate <lead_id>",
		Short:       "Run closed-loop investigation pipeline on a lead",
		Long:        "Run closed-loop investigation pipeline on a lead\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		Annotations: map[string]string{"tier": "pro", "audit": "1"},
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			path := "/v1/prospect/leads/" + args[0] + "/investigate"
			data, err := util.ServicePost(cmd.Context(), cfg.APIOrigin, path, token, nil)
			if err != nil {
				return err
			}

			printOrJSON(data, asJSON, func(b []byte) {
				var out struct {
					InvestigationID string  `json:"investigation_id"`
					AggregateScore  float64 `json:"aggregate_score"`
					BudgetLevel     string  `json:"budget_level"`
					ClaudeUsed      int     `json:"claude_used"`
					ClaudeSummary   *struct {
						Summary         string   `json:"summary"`
						Impact          string   `json:"impact"`
						Recommendations []string `json:"recommendations"`
					} `json:"claude_summary"`
					Steps []struct {
						Service        string   `json:"service"`
						Score          *float64 `json:"score"`
						Findings       []string `json:"findings"`
						Recommendation string   `json:"recommendation"`
						DurationMs     int      `json:"duration_ms"`
						Status         string   `json:"status"`
					} `json:"steps"`
					Requirements []struct {
						Category    string `json:"category"`
						Description string `json:"description"`
					} `json:"requirements"`
				}
				if json.Unmarshal(b, &out) == nil {
					fmt.Printf("Investigation: %s\n", out.InvestigationID)
					fmt.Printf("Aggregate Score: %.1f  Budget: %s  Synthesis: deterministic\n\n", out.AggregateScore, out.BudgetLevel)

					fmt.Printf("%-10s %-8s %-6s %s\n", "SERVICE", "STATUS", "SCORE", "FINDINGS")
					fmt.Println(strings.Repeat("-", 80))
					for _, s := range out.Steps {
						scoreStr := "-"
						if s.Score != nil {
							scoreStr = fmt.Sprintf("%.0f", *s.Score)
						}
						findingsStr := strings.Join(s.Findings, "; ")
						if len(findingsStr) > 50 {
							findingsStr = findingsStr[:47] + "..."
						}
						fmt.Printf("%-10s %-8s %-6s %s\n", s.Service, s.Status, scoreStr, findingsStr)
					}

					if len(out.Requirements) > 0 {
						fmt.Printf("\nRequirements (%d):\n", len(out.Requirements))
						for _, r := range out.Requirements {
							fmt.Printf("  [%s] %s\n", r.Category, r.Description)
						}
					}

					if out.ClaudeSummary != nil {
						fmt.Printf("\nSynthesis:\n  %s\n", out.ClaudeSummary.Summary)
						fmt.Printf("  Impact: %s\n", out.ClaudeSummary.Impact)
						for _, r := range out.ClaudeSummary.Recommendations {
							fmt.Printf("  - %s\n", r)
						}
					}
				}
			})
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// ---- prospect investigation ----

func cmdProspectInvestigation(cfg *config.Config, st store.Store) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:         "investigation <investigation_id>",
		Short:       "Get full details of an investigation",
		Annotations: map[string]string{"tier": "free"},
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			path := "/v1/prospect/investigations/" + args[0]
			data, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin, path, token)
			if err != nil {
				return err
			}

			printOrJSON(data, asJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// ---- prospect investigations ----

func cmdProspectInvestigations(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		asJSON bool
		leadID string
		status string
	)

	cmd := &cobra.Command{
		Use:         "investigations",
		Short:       "List investigations with optional filters",
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			params := url.Values{}
			if leadID != "" {
				params.Set("lead_id", leadID)
			}
			if status != "" {
				params.Set("status", status)
			}

			path := "/v1/prospect/investigations"
			if len(params) > 0 {
				path += "?" + params.Encode()
			}

			data, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin, path, token)
			if err != nil {
				return err
			}

			printOrJSON(data, asJSON, func(b []byte) {
				var out struct {
					Items []struct {
						InvestigationID string  `json:"investigation_id"`
						LeadID          string  `json:"lead_id"`
						EntityName      string  `json:"entity_name"`
						VulnerabilityID string  `json:"vulnerability_id"`
						Severity        string  `json:"severity"`
						Status          string  `json:"status"`
						AggregateScore  float64 `json:"aggregate_score"`
						BudgetLevel     string  `json:"budget_level"`
						CreatedAt       string  `json:"created_at"`
					} `json:"items"`
				}
				if json.Unmarshal(b, &out) == nil {
					fmt.Printf("%-38s %-20s %-18s %-10s %-12s %-8s %s\n",
						"INVESTIGATION", "ENTITY", "SIGNAL ID", "SEVERITY", "STATUS", "SCORE", "CREATED")
					fmt.Println(strings.Repeat("-", 120))
					for _, item := range out.Items {
						created := item.CreatedAt
						if len(created) > 10 {
							created = created[:10]
						}
						name := item.EntityName
						if len(name) > 20 {
							name = name[:17] + "..."
						}
						sigID := item.VulnerabilityID
						if len(sigID) > 18 {
							sigID = sigID[:15] + "..."
						}
						fmt.Printf("%-38s %-20s %-18s %-10s %-12s %-8.1f %s\n",
							item.InvestigationID, name, sigID, item.Severity,
							item.Status, item.AggregateScore, created)
					}
					fmt.Printf("\n%d investigations\n", len(out.Items))
				}
			})
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().StringVar(&leadID, "lead", "", "Filter by lead ID")
	cmd.Flags().StringVar(&status, "status", "", "Filter by status")
	return cmd
}

// ---- prospect solve ----

func cmdProspectSolve(cfg *config.Config, st store.Store) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:         "solve <investigation_id>",
		Short:       "Auto-resolve investigation requirements (add keywords, monitors, etc.)",
		Long:        "Auto-resolve investigation requirements (add keywords, monitors, etc.)\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		Annotations: map[string]string{"tier": "pro", "audit": "1"},
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			path := "/v1/prospect/investigations/" + args[0] + "/solve"
			data, err := util.ServicePost(cmd.Context(), cfg.APIOrigin, path, token, nil)
			if err != nil {
				return err
			}

			printOrJSON(data, asJSON, func(b []byte) {
				var out struct {
					OK              bool     `json:"ok"`
					InvestigationID string   `json:"investigation_id"`
					ResolvedCount   int      `json:"resolved_count"`
					UnresolvedCount int      `json:"unresolved_count"`
					ActionsTaken    []string `json:"actions_taken"`
				}
				if json.Unmarshal(b, &out) == nil {
					fmt.Printf("Investigation: %s\n", out.InvestigationID)
					fmt.Printf("Resolved: %d  Unresolved: %d\n\n", out.ResolvedCount, out.UnresolvedCount)
					if len(out.ActionsTaken) > 0 {
						fmt.Println("Actions taken:")
						for _, a := range out.ActionsTaken {
							fmt.Printf("  - %s\n", a)
						}
					}
					if out.UnresolvedCount > 0 {
						fmt.Printf("\n%d requirement(s) need manual resolution\n", out.UnresolvedCount)
					}
				}
			})
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// ---- prospect re-investigate ----

func cmdProspectReInvestigate(cfg *config.Config, st store.Store) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:         "re-investigate <lead_id>",
		Short:       "Re-run investigation pipeline and compare risk scores",
		Long:        "Re-run investigation pipeline and compare risk scores\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		Annotations: map[string]string{"tier": "pro", "audit": "1"},
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			path := "/v1/prospect/leads/" + args[0] + "/re-investigate"
			data, err := util.ServicePost(cmd.Context(), cfg.APIOrigin, path, token, nil)
			if err != nil {
				return err
			}

			printOrJSON(data, asJSON, func(b []byte) {
				var out struct {
					InvestigationID string   `json:"investigation_id"`
					RiskScoreBefore *float64 `json:"risk_score_before"`
					RiskScoreAfter  float64  `json:"risk_score_after"`
					RiskReduction   *float64 `json:"risk_reduction"`
					BudgetLevel     string   `json:"budget_level"`
					Steps           []struct {
						Service    string   `json:"service"`
						Score      *float64 `json:"score"`
						Findings   []string `json:"findings"`
						DurationMs int      `json:"duration_ms"`
						Status     string   `json:"status"`
					} `json:"steps"`
				}
				if json.Unmarshal(b, &out) == nil {
					fmt.Printf("Re-investigation: %s\n", out.InvestigationID)
					if out.RiskScoreBefore != nil {
						fmt.Printf("Risk Before: %.1f  After: %.1f", *out.RiskScoreBefore, out.RiskScoreAfter)
						if out.RiskReduction != nil {
							delta := *out.RiskReduction
							if delta > 0 {
								fmt.Printf("  Reduction: %.1f (improved)\n", delta)
							} else if delta < 0 {
								fmt.Printf("  Change: +%.1f (worsened)\n", -delta)
							} else {
								fmt.Printf("  Change: 0 (unchanged)\n")
							}
						} else {
							fmt.Println()
						}
					} else {
						fmt.Printf("Risk Score: %.1f (no prior baseline)\n", out.RiskScoreAfter)
					}

					fmt.Printf("\n%-10s %-8s %-6s %s\n", "SERVICE", "STATUS", "SCORE", "FINDINGS")
					fmt.Println(strings.Repeat("-", 70))
					for _, s := range out.Steps {
						scoreStr := "-"
						if s.Score != nil {
							scoreStr = fmt.Sprintf("%.0f", *s.Score)
						}
						findingsStr := strings.Join(s.Findings, "; ")
						if len(findingsStr) > 45 {
							findingsStr = findingsStr[:42] + "..."
						}
						fmt.Printf("%-10s %-8s %-6s %s\n", s.Service, s.Status, scoreStr, findingsStr)
					}
				}
			})
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// ---- prospect pipeline ----

func cmdProspectPipeline(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		asJSON      bool
		maxLeads    int
		threshold   float64
		signalType  string
		targetName  string
		usePlanner  bool
		planSchema  string
		saveReports bool
		reportDir   string
	)

	cmd := &cobra.Command{
		Use:         "pipeline",
		Short:       "Run full prospect pipeline: crawl, investigate, draft outreach",
		Long:        "Run full prospect pipeline: crawl, investigate, draft outreach\n\nRequires: Admin access",
		Annotations: map[string]string{"tier": "admin", "audit": "1", "gate": "prospect"},
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			// If --target is set, resolve and run targeted pipeline
			if targetName != "" {
				return runTargetedPipeline(cmd, cfg, st, token, targetName, maxLeads, threshold, asJSON)
			}

			// Step 1: Trigger crawl
			fmt.Println("[1/3] Triggering crawl...")
			_, err = util.ServicePost(cmd.Context(), cfg.APIOrigin, "/v1/prospect/crawl", token, nil)
			if err != nil {
				fmt.Printf("  Crawl trigger: %v (continuing)\n", err)
			} else {
				fmt.Println("  Crawl triggered")
			}

			// Step 2: Auto-investigate
			fmt.Printf("[2/3] Auto-investigating top %d leads...\n", maxLeads)
			invPayload := map[string]interface{}{
				"max_leads": maxLeads,
			}
			if signalType != "" {
				invPayload["signal_type"] = signalType
			}
			invData, err := util.ServicePost(cmd.Context(), cfg.APIOrigin, "/v1/prospect/auto-investigate", token, invPayload)
			if err != nil {
				return fmt.Errorf("auto-investigate failed: %w", err)
			}

			var invOut struct {
				OK           bool `json:"ok"`
				Investigated int  `json:"investigated"`
				Leads        []struct {
					LeadID         string   `json:"lead_id"`
					AggregateScore float64  `json:"aggregate_score"`
					Threats        []string `json:"threats"`
				} `json:"leads"`
			}
			if err := json.Unmarshal(invData, &invOut); err != nil {
				return fmt.Errorf("parse auto-investigate response: %w", err)
			}

			fmt.Printf("  Investigated %d leads (synthesis: deterministic)\n", invOut.Investigated)

			// Step 3: Draft outreach for leads above threshold
			drafted := 0
			for _, lead := range invOut.Leads {
				if lead.AggregateScore >= threshold {
					fmt.Printf("[3/3] Drafting outreach for %s (score %.1f)...\n", lead.LeadID, lead.AggregateScore)
					outreachPayload := map[string]interface{}{}
					_, oErr := util.ServicePost(cmd.Context(), cfg.APIOrigin,
						"/v1/prospect/leads/"+lead.LeadID+"/outreach", token, outreachPayload)
					if oErr != nil {
						fmt.Printf("  Outreach draft failed for %s: %v\n", lead.LeadID, oErr)
					} else {
						drafted++
						fmt.Printf("  Outreach drafted for %s\n", lead.LeadID)
					}
				}
			}

			// Step 3b (optional): Run planner on investigated leads
			planned := 0
			if usePlanner {
				missionPath := findMissionFile()
				if missionPath == "" {
					fmt.Println("  Warning: cannot find mission.js, skipping planner")
				} else {
					services, mErr := planner.ParseMissionFile(missionPath)
					if mErr != nil {
						fmt.Printf("  Warning: parse mission: %v, skipping planner\n", mErr)
					} else {
						for _, lead := range invOut.Leads {
							if lead.AggregateScore < threshold {
								continue
							}
							// Run semantic match + plan for each lead
							corpus := planner.BuildCorpus(services, "finance")
							matches := planner.MatchTextToUseCases(
								lead.LeadID, corpus, 5, 0.1)
							_ = matches // enrichment for future use

							// Build minimal context and run pipeline
							ctx := &planner.ProspectContext{
								LeadID:        lead.LeadID,
								ServiceScores: make(map[string]float64),
								Findings:      make(map[string]string),
							}
							planCfg := planner.ProspectToPlanConfig(ctx, planSchema)
							result := planner.RunMissionPipeline(services, "finance", planCfg)

							if result != nil {
								schemaObj := planner.LookupSchema(planSchema)
								doc := planner.BuildRequirementsDoc(result, schemaObj)

								if saveReports && reportDir != "" {
									dir := filepath.Join(reportDir, lead.LeadID)
									if mkErr := os.MkdirAll(dir, 0755); mkErr == nil {
										reqMD := planner.FormatRequirementsMarkdown(doc, planCfg)
										_ = os.WriteFile(filepath.Join(dir, "requirements.md"), []byte(reqMD), 0644)
										archMD := planner.FormatArchitectureMarkdown(doc, result.FeatureGraphs)
										_ = os.WriteFile(filepath.Join(dir, "architecture.md"), []byte(archMD), 0644)
									}
								}

								planned++
								fmt.Printf("  Planned %s: %d coords, %d requirements\n",
									lead.LeadID, len(result.Coordinates), doc.Provenance.RequirementCount)
							}
						}
					}
				}
			}

			if asJSON {
				summary := map[string]interface{}{
					"investigated": invOut.Investigated,
					"drafted":      drafted,
					"planned":      planned,
					"leads":        invOut.Leads,
				}
				b, _ := json.MarshalIndent(summary, "", "  ")
				fmt.Println(string(b))
			} else {
				fmt.Printf("\nPipeline complete: %d investigated, %d outreach drafted, %d planned (threshold %.0f)\n",
					invOut.Investigated, drafted, planned, threshold)
			}

			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().IntVar(&maxLeads, "max-leads", 5, "Max leads to investigate")
	cmd.Flags().Float64Var(&threshold, "threshold", 60.0, "Min aggregate score for outreach draft")
	cmd.Flags().StringVar(&signalType, "signal-type", "", "Filter by signal type (vulnerability, regulatory, performance, incident)")
	cmd.Flags().StringVar(&targetName, "target", "", "Target company name or ID for targeted pipeline")
	cmd.Flags().BoolVar(&usePlanner, "planner", false, "Run lagrangian planner after investigation")
	cmd.Flags().StringVar(&planSchema, "schema", "finance", "Aggregation schema for planner: default, finance, or minimal")
	cmd.Flags().BoolVar(&saveReports, "save-reports", false, "Save plan output to --report-dir")
	cmd.Flags().StringVar(&reportDir, "report-dir", "", "Directory for saved plan reports")
	return cmd
}

// runTargetedPipeline executes crawl→investigate→outreach→report for a single target company.
func runTargetedPipeline(cmd *cobra.Command, cfg *config.Config, _ store.Store, token, targetName string, maxLeads int, threshold float64, asJSON bool) error {
	// Step 1: Resolve target
	fmt.Printf("[1/4] Resolving target %q...\n", targetName)
	params := url.Values{"q": {targetName}, "limit": {"1"}}
	tData, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin, "/v1/prospect/targets?"+params.Encode(), token)
	if err != nil {
		return fmt.Errorf("target lookup failed: %w", err)
	}

	var tOut struct {
		Items []struct {
			TargetID string `json:"target_id"`
			Name     string `json:"name"`
			Ticker   string `json:"ticker"`
		} `json:"items"`
	}
	if err := json.Unmarshal(tData, &tOut); err != nil || len(tOut.Items) == 0 {
		return fmt.Errorf("target %q not found", targetName)
	}
	target := tOut.Items[0]
	fmt.Printf("  Target: %s (%s) [%s]\n", target.Name, target.Ticker, target.TargetID)

	// Step 2: Targeted crawl
	fmt.Printf("[2/4] Crawling sources for %s...\n", target.Name)
	crawlData, err := util.ServicePost(cmd.Context(), cfg.APIOrigin,
		"/v1/prospect/targets/"+target.TargetID+"/crawl", token, nil)
	if err != nil {
		fmt.Printf("  Crawl: %v (continuing)\n", err)
	} else {
		var crawlOut struct {
			TotalFound   int `json:"total_found"`
			TotalWritten int `json:"total_written"`
		}
		if json.Unmarshal(crawlData, &crawlOut) == nil {
			fmt.Printf("  Found %d signals, %d new leads written\n", crawlOut.TotalFound, crawlOut.TotalWritten)
		}
	}

	// Step 3: Auto-investigate targeted leads
	fmt.Printf("[3/4] Investigating top %d leads...\n", maxLeads)
	invPayload := map[string]interface{}{
		"max_leads": maxLeads,
		"target_id": target.TargetID,
	}
	invData, err := util.ServicePost(cmd.Context(), cfg.APIOrigin,
		"/v1/prospect/auto-investigate", token, invPayload)
	if err != nil {
		return fmt.Errorf("auto-investigate failed: %w", err)
	}

	var invOut struct {
		OK           bool `json:"ok"`
		Investigated int  `json:"investigated"`
		Leads        []struct {
			LeadID         string   `json:"lead_id"`
			AggregateScore float64  `json:"aggregate_score"`
			Threats        []string `json:"threats"`
		} `json:"leads"`
	}
	if err := json.Unmarshal(invData, &invOut); err != nil {
		return fmt.Errorf("parse investigate response: %w", err)
	}
	fmt.Printf("  Investigated %d leads\n", invOut.Investigated)

	// Step 4: Draft outreach for leads above threshold
	drafted := 0
	for _, lead := range invOut.Leads {
		if lead.AggregateScore >= threshold {
			fmt.Printf("[4/4] Drafting outreach for %s (score %.1f)...\n", lead.LeadID, lead.AggregateScore)
			_, oErr := util.ServicePost(cmd.Context(), cfg.APIOrigin,
				"/v1/prospect/leads/"+lead.LeadID+"/outreach", token, map[string]interface{}{})
			if oErr != nil {
				fmt.Printf("  Outreach draft failed for %s: %v\n", lead.LeadID, oErr)
			} else {
				drafted++
			}
		}
	}

	if asJSON {
		summary := map[string]interface{}{
			"target":       target,
			"investigated": invOut.Investigated,
			"drafted":      drafted,
			"leads":        invOut.Leads,
		}
		b, _ := json.MarshalIndent(summary, "", "  ")
		fmt.Println(string(b))
	} else {
		fmt.Printf("\nTargeted pipeline complete for %s: %d investigated, %d outreach drafted\n",
			target.Name, invOut.Investigated, drafted)
		fmt.Printf("Generate report: haiphen prospect report %q\n", target.Name)
	}

	return nil
}

// ---- prospect target ----

func cmdProspectTarget(cfg *config.Config, st store.Store) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "target",
		Short: "Manage prospect targets (Fortune 500 companies)",
	}

	cmd.AddCommand(
		cmdProspectTargetList(cfg, st),
		cmdProspectTargetGet(cfg, st),
		cmdProspectTargetAdd(cfg, st),
		cmdProspectTargetRemove(cfg, st),
	)
	return cmd
}

func cmdProspectTargetList(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		asJSON bool
		sector string
		query  string
		limit  int
	)

	cmd := &cobra.Command{
		Use:         "list",
		Short:       "List prospect targets",
		Annotations: map[string]string{"tier": "free", "gate": "prospect"},
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			params := url.Values{}
			if sector != "" {
				params.Set("sector", sector)
			}
			if query != "" {
				params.Set("q", query)
			}
			if limit > 0 {
				params.Set("limit", fmt.Sprintf("%d", limit))
			}

			path := "/v1/prospect/targets"
			if len(params) > 0 {
				path += "?" + params.Encode()
			}

			data, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin, path, token)
			if err != nil {
				return err
			}

			printOrJSON(data, asJSON, func(b []byte) {
				var out struct {
					Items []struct {
						TargetID           string `json:"target_id"`
						Name               string `json:"name"`
						Ticker             string `json:"ticker"`
						Sector             string `json:"sector"`
						Status             string `json:"status"`
						LeadCount          int    `json:"lead_count"`
						InvestigationCount int    `json:"investigation_count"`
					} `json:"items"`
				}
				if json.Unmarshal(b, &out) == nil {
					fmt.Printf("%-24s %-26s %-6s %-16s %-8s %-6s %s\n",
						"TARGET ID", "NAME", "TICK", "SECTOR", "STATUS", "LEADS", "INVEST")
					fmt.Println(strings.Repeat("-", 100))
					for _, t := range out.Items {
						name := t.Name
						if len(name) > 26 {
							name = name[:23] + "..."
						}
						sect := t.Sector
						if len(sect) > 16 {
							sect = sect[:13] + "..."
						}
						tick := t.Ticker
						if tick == "" {
							tick = "-"
						}
						fmt.Printf("%-24s %-26s %-6s %-16s %-8s %-6d %d\n",
							t.TargetID, name, tick, sect, t.Status, t.LeadCount, t.InvestigationCount)
					}
					fmt.Printf("\n%d targets\n", len(out.Items))
				}
			})
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().StringVar(&sector, "sector", "", "Filter by sector (Financials, Technology, etc.)")
	cmd.Flags().StringVar(&query, "q", "", "Search by name")
	cmd.Flags().IntVar(&limit, "limit", 0, "Max results")
	return cmd
}

func cmdProspectTargetGet(cfg *config.Config, st store.Store) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:         "get <target_id_or_name>",
		Short:       "Get full target profile with lead and investigation summary",
		Annotations: map[string]string{"tier": "free"},
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			targetID := args[0]
			// If it doesn't look like a target_id, resolve by name
			if !strings.HasPrefix(targetID, "t-") {
				targetID, err = resolveTargetID(cmd, cfg, token, args[0])
				if err != nil {
					return err
				}
			}

			data, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin, "/v1/prospect/targets/"+targetID, token)
			if err != nil {
				return err
			}

			printOrJSON(data, asJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func cmdProspectTargetAdd(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		asJSON   bool
		name     string
		ticker   string
		domain   string
		cik      string
		industry string
		sector   string
	)

	cmd := &cobra.Command{
		Use:         "add",
		Short:       "Add a new prospect target",
		Long:        "Add a new prospect target\n\nRequires: Admin access",
		Annotations: map[string]string{"tier": "admin", "audit": "1"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" {
				return fmt.Errorf("--name is required")
			}

			token, err := requireToken(st)
			if err != nil {
				return err
			}

			body := map[string]interface{}{"name": name}
			if ticker != "" {
				body["ticker"] = ticker
			}
			if domain != "" {
				body["domains"] = fmt.Sprintf("[%q]", domain)
			}
			if cik != "" {
				body["cik"] = cik
			}
			if industry != "" {
				body["industry"] = industry
			}
			if sector != "" {
				body["sector"] = sector
			}

			data, err := util.ServicePost(cmd.Context(), cfg.APIOrigin, "/v1/prospect/targets", token, body)
			if err != nil {
				return err
			}

			printOrJSON(data, asJSON, func(b []byte) {
				var out struct {
					OK       bool   `json:"ok"`
					TargetID string `json:"target_id"`
				}
				if json.Unmarshal(b, &out) == nil && out.OK {
					fmt.Printf("Target created: %s\n", out.TargetID)
				} else {
					printJSON(b)
				}
			})
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().StringVar(&name, "name", "", "Company name (required)")
	cmd.Flags().StringVar(&ticker, "ticker", "", "Stock ticker")
	cmd.Flags().StringVar(&domain, "domain", "", "Primary domain")
	cmd.Flags().StringVar(&cik, "cik", "", "SEC CIK number")
	cmd.Flags().StringVar(&industry, "industry", "", "Industry")
	cmd.Flags().StringVar(&sector, "sector", "", "Sector")
	return cmd
}

func cmdProspectTargetRemove(cfg *config.Config, st store.Store) *cobra.Command {
	cmd := &cobra.Command{
		Use:         "remove <target_id>",
		Short:       "Archive a prospect target (soft delete)",
		Long:        "Archive a prospect target (soft delete)\n\nRequires: Admin access",
		Annotations: map[string]string{"tier": "admin", "audit": "1"},
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			_, err = util.ServiceDelete(cmd.Context(), cfg.APIOrigin, "/v1/prospect/targets/"+args[0], token)
			if err != nil {
				return err
			}

			fmt.Printf("Target %s archived\n", args[0])
			return nil
		},
	}
	return cmd
}

// ---- prospect report ----

func cmdProspectReport(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		asJSON       bool
		output       string
		compile      bool
		usePlanner   bool
		planSchema   string
		planDir      string
		offline      bool
	)

	cmd := &cobra.Command{
		Use:         "report <target_name_or_id>",
		Short:       "Generate a LaTeX research report for a target company",
		Long: `Generate a LaTeX research report for a target company.

With --planner, inject lagrangian planner sections (Architecture Overview,
Implementation Workstreams, MVP Roadmap, Tool Coverage) into the report.
Use --plan-dir to load plan artifacts from a local directory instead of the API.

Requires: Pro plan or higher
Upgrade: https://haiphen.io/#pricing`,
		Annotations: map[string]string{"tier": "pro", "gate": "prospect"},
		Args:        cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			// Offline mode: generate report locally without API
			if offline {
				if planDir == "" {
					return fmt.Errorf("--plan-dir is required with --offline")
				}
				entityName := "Report"
				if len(args) > 0 {
					entityName = args[0]
				}

				// Load plan artifacts from plan-dir
				doc, traj, pctx, archMap := loadPlanArtifacts(planDir)

				// Build report context from prospect_context + args
				rctx := &report.PlanReportContext{EntityName: entityName, MermaidDiagrams: archMap}
				if pctx != nil {
					rctx.Services = pctx.ServiceScores
					rctx.Findings = pctx.Findings
					// Extract problem/solution from requirements tags
					for _, r := range pctx.Requirements {
						if strings.HasPrefix(r, "[Problem] ") {
							rctx.Problem = strings.TrimPrefix(r, "[Problem] ")
						} else if strings.HasPrefix(r, "[Solution] ") {
							rctx.Solution = strings.TrimPrefix(r, "[Solution] ")
						}
					}
					if pctx.CrawledText != "" {
						rctx.EntityContext = pctx.CrawledText
					}
				}

				// Generate plan-focused LaTeX document
				latex := report.RenderPlanReport(entityName, doc, traj, rctx)

				// Write .tex file
				outPath := output
				if outPath == "" {
					outPath = filepath.Join(planDir, "report.tex")
				}
				if err := os.WriteFile(outPath, []byte(latex), 0644); err != nil {
					return fmt.Errorf("write report: %w", err)
				}
				fmt.Printf("Report saved: %s\n", outPath)

				// Optionally compile to PDF
				if compile {
					fmt.Println("Compiling LaTeX to PDF...")
					outDir := filepath.Dir(outPath)
					if outDir == "" || outDir == "." {
						outDir, _ = os.Getwd()
					}
					if err := report.WriteLogoFile(outDir); err != nil {
						fmt.Printf("  Warning: could not write logo: %v\n", err)
					}
					pdfPath := strings.TrimSuffix(outPath, filepath.Ext(outPath)) + ".pdf"
					_ = util.RunCommand("pdflatex", "-interaction=nonstopmode", "-output-directory="+outDir, outPath)
					_ = util.RunCommand("pdflatex", "-interaction=nonstopmode", "-output-directory="+outDir, outPath)
					if _, statErr := os.Stat(pdfPath); statErr != nil {
						fmt.Println("  pdflatex failed to produce PDF.")
						fmt.Println("  Install TeX Live (brew install --cask mactex) or compile manually.")
					} else {
						fmt.Printf("PDF generated: %s\n", pdfPath)
					}
				}
				return nil
			}

			token, err := requireToken(st)
			if err != nil {
				return err
			}

			targetID := args[0]
			if !strings.HasPrefix(targetID, "t-") {
				targetID, err = resolveTargetID(cmd, cfg, token, args[0])
				if err != nil {
					return err
				}
			}

			fmt.Printf("Generating report for %s...\n", targetID)

			data, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin,
				"/v1/prospect/targets/"+targetID+"/report?format=latex", token)
			if err != nil {
				return err
			}

			// Optionally inject planner sections
			if usePlanner {
				fmt.Println("Injecting planner sections...")
				var plannerLatex string
				if planDir != "" {
					plannerLatex = loadLocalPlannerSections(planDir)
				}
				if plannerLatex == "" {
					plannerLatex = fetchPlannerSections(cmd, cfg, token, targetID, planSchema)
				}
				if plannerLatex != "" {
					// Insert before \end{document}
					content := string(data)
					endDocIdx := strings.LastIndex(content, "\\end{document}")
					if endDocIdx > 0 {
						content = content[:endDocIdx] + "\n" + plannerLatex + "\n" + content[endDocIdx:]
						data = []byte(content)
					}
				}
			}

			if asJSON {
				result := map[string]string{
					"target_id": targetID,
					"format":    "latex",
					"content":   string(data),
				}
				b, _ := json.MarshalIndent(result, "", "  ")
				fmt.Println(string(b))
				return nil
			}

			// Determine output path
			outPath := output
			if outPath == "" {
				slug := strings.ReplaceAll(targetID, "t-", "")
				date := time.Now().Format("2006-01-02")
				outPath = fmt.Sprintf("haiphen-report-%s-%s.tex", slug, date)
			}

			if err := os.WriteFile(outPath, data, 0644); err != nil {
				return fmt.Errorf("write report: %w", err)
			}
			fmt.Printf("Report saved: %s\n", outPath)

			// Optionally compile to PDF
			if compile {
				fmt.Println("Compiling LaTeX to PDF...")
				outDir := filepath.Dir(outPath)
				if outDir == "" || outDir == "." {
					outDir, _ = os.Getwd()
				}

				// Extract logo file alongside .tex for \includegraphics
				if err := report.WriteLogoFile(outDir); err != nil {
					fmt.Printf("  Warning: could not write logo: %v\n", err)
				}

				pdfPath := strings.TrimSuffix(outPath, filepath.Ext(outPath)) + ".pdf"
				// Run pdflatex twice for LastPage ref resolution.
				_ = util.RunCommand("pdflatex", "-interaction=nonstopmode", "-output-directory="+outDir, outPath)
				_ = util.RunCommand("pdflatex", "-interaction=nonstopmode", "-output-directory="+outDir, outPath)

				if _, statErr := os.Stat(pdfPath); statErr != nil {
					fmt.Println("  pdflatex failed to produce PDF.")
					fmt.Println("  Install TeX Live (brew install --cask mactex) or compile manually.")
				} else {
					fmt.Printf("PDF generated: %s\n", pdfPath)
				}
			}

			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().StringVar(&output, "output", "", "Output file path (default: haiphen-report-{slug}-{date}.tex)")
	cmd.Flags().BoolVar(&compile, "compile", false, "Compile LaTeX to PDF using pdflatex")
	cmd.Flags().BoolVar(&usePlanner, "planner", false, "Inject lagrangian planner sections into report")
	cmd.Flags().StringVar(&planSchema, "schema", "finance", "Aggregation schema for planner: default, finance, or minimal")
	cmd.Flags().StringVar(&planDir, "plan-dir", "", "Local plan artifacts directory (requirements.json, trajectory.json)")
	cmd.Flags().BoolVar(&offline, "offline", false, "Generate report locally without API (requires --plan-dir)")
	return cmd
}

// loadLocalPlannerSections loads plan artifacts from a local directory and renders LaTeX.
func loadLocalPlannerSections(dir string) string {
	doc, traj, _, _ := loadPlanArtifacts(dir)
	if doc == nil {
		return ""
	}
	return report.RequirementsToLaTeX(doc, traj)
}

// loadPlanArtifacts loads RequirementsDoc, TrajectoryData, ProspectContext,
// and architecture Mermaid diagrams from a local plan directory.
func loadPlanArtifacts(dir string) (*planner.RequirementsDoc, *planner.TrajectoryData, *planner.ProspectContext, map[string]string) {
	reqData, err := os.ReadFile(filepath.Join(dir, "requirements.json"))
	if err != nil {
		fmt.Printf("  Warning: no requirements.json in %s: %v\n", dir, err)
		return nil, nil, nil, nil
	}
	var doc planner.RequirementsDoc
	if err := json.Unmarshal(reqData, &doc); err != nil {
		fmt.Printf("  Warning: invalid requirements.json: %v\n", dir, err)
		return nil, nil, nil, nil
	}

	var traj *planner.TrajectoryData
	if trajData, err := os.ReadFile(filepath.Join(dir, "trajectory.json")); err == nil {
		var td planner.TrajectoryData
		if json.Unmarshal(trajData, &td) == nil {
			traj = &td
		}
	}

	var pctx *planner.ProspectContext
	if ctxData, err := os.ReadFile(filepath.Join(dir, "prospect_context.json")); err == nil {
		var pc planner.ProspectContext
		if json.Unmarshal(ctxData, &pc) == nil {
			pctx = &pc
		}
	}

	// Load architecture.md Mermaid diagrams (graceful: empty map if missing)
	archMap := make(map[string]string)
	if archData, err := os.ReadFile(filepath.Join(dir, "architecture.md")); err == nil {
		archMap = report.ParseMermaidBlocks(string(archData))
		fmt.Printf("  Loaded architecture.md: %d Mermaid diagrams\n", len(archMap))
	}

	fmt.Printf("  Loaded plan: %d coordinates, %d requirements\n",
		len(doc.Coordinates), doc.Provenance.RequirementCount)
	return &doc, traj, pctx, archMap
}

// fetchPlannerSections loads investigation plans for a target and renders them as LaTeX.
func fetchPlannerSections(cmd *cobra.Command, cfg *config.Config, token, targetID, schema string) string {
	// Fetch investigations for this target
	invData, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin,
		"/v1/prospect/investigations?target_id="+targetID, token)
	if err != nil {
		fmt.Printf("  Warning: could not fetch investigations: %v\n", err)
		return ""
	}

	var invList struct {
		Items []struct {
			InvestigationID string `json:"investigation_id"`
		} `json:"items"`
	}
	if json.Unmarshal(invData, &invList) != nil || len(invList.Items) == 0 {
		fmt.Println("  No investigations found for target")
		return ""
	}

	// Try to load stored plans
	var allDocs []*planner.RequirementsDoc
	for _, inv := range invList.Items {
		planData, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin,
			"/v1/prospect/investigations/"+inv.InvestigationID+"/plan", token)
		if err != nil {
			continue
		}

		var plan struct {
			RequirementsJSON string `json:"requirements_json"`
		}
		if json.Unmarshal(planData, &plan) != nil || plan.RequirementsJSON == "" {
			continue
		}

		var doc planner.RequirementsDoc
		if json.Unmarshal([]byte(plan.RequirementsJSON), &doc) == nil {
			allDocs = append(allDocs, &doc)
		}
	}

	if len(allDocs) == 0 {
		fmt.Println("  No stored plans found; run 'prospect plan <investigation_id>' first")
		return ""
	}

	// Render the first (most recent) plan as LaTeX
	fmt.Printf("  Found %d plan(s), rendering LaTeX sections\n", len(allDocs))
	return report.RequirementsToLaTeX(allDocs[0])
}

// resolveTargetID looks up a target by name and returns its target_id.
func resolveTargetID(cmd *cobra.Command, cfg *config.Config, token, name string) (string, error) {
	params := url.Values{"q": {name}, "limit": {"1"}}
	data, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin, "/v1/prospect/targets?"+params.Encode(), token)
	if err != nil {
		return "", fmt.Errorf("target lookup failed: %w", err)
	}
	var out struct {
		Items []struct {
			TargetID string `json:"target_id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(data, &out); err != nil || len(out.Items) == 0 {
		return "", fmt.Errorf("target %q not found", name)
	}
	return out.Items[0].TargetID, nil
}

// findMissionFile locates mission.js by searching common locations relative to the CLI binary.
func findMissionFile() string {
	candidates := []string{
		filepath.Join(os.Getenv("HOME"), "Desktop", "haiphen-aboutme", "docs", "components", "mission", "mission.js"),
	}
	// Also check relative to executable
	if exe, err := os.Executable(); err == nil {
		root := filepath.Dir(filepath.Dir(exe))
		candidates = append(candidates,
			filepath.Join(root, "docs", "components", "mission", "mission.js"),
			filepath.Join(root, "..", "docs", "components", "mission", "mission.js"),
		)
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

// ---- prospect match ----

func cmdProspectMatch(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		asJSON    bool
		lens      string
		topK      int
		threshold float64
		text      string
		mission   string
	)

	cmd := &cobra.Command{
		Use:   "match [lead_id]",
		Short: "Semantic use-case matching — score text against mission.js use cases",
		Long: `Score arbitrary text (or a lead's description) against all mission.js use cases
using TF-IDF cosine similarity. Returns ranked matches showing which services
and use cases are most relevant.

Use --text for ad-hoc matching, or pass a lead_id to match against a lead's description.`,
		Annotations: map[string]string{"tier": "free"},
		Args:        cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			// Resolve input text
			matchText := text
			if matchText == "" && len(args) == 1 {
				// Fetch lead from API
				token, err := requireToken(st)
				if err != nil {
					return err
				}
				data, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin, "/v1/prospect/leads/"+args[0], token)
				if err != nil {
					return fmt.Errorf("fetch lead: %w", err)
				}
				var lead struct {
					EntityName      string `json:"entity_name"`
					VulnerabilityID string `json:"vulnerability_id"`
					Description     string `json:"description"`
					ClaudeSummary   string `json:"claude_summary"`
				}
				if err := json.Unmarshal(data, &lead); err != nil {
					return fmt.Errorf("parse lead: %w", err)
				}
				matchText = lead.EntityName + " " + lead.VulnerabilityID + " " + lead.Description + " " + lead.ClaudeSummary
			}
			if matchText == "" {
				return fmt.Errorf("provide --text or a lead_id")
			}

			// Load mission.js
			missionPath := mission
			if missionPath == "" {
				missionPath = findMissionFile()
			}
			if missionPath == "" {
				return fmt.Errorf("cannot find mission.js; use --mission to specify path")
			}

			services, err := planner.ParseMissionFile(missionPath)
			if err != nil {
				return fmt.Errorf("parse mission: %w", err)
			}

			corpus := planner.BuildCorpus(services, lens)
			matches := planner.MatchTextToUseCases(matchText, corpus, topK, threshold)

			if asJSON {
				b, _ := json.MarshalIndent(matches, "", "  ")
				fmt.Println(string(b))
				return nil
			}

			if len(matches) == 0 {
				fmt.Println("No matches above threshold")
				return nil
			}

			fmt.Printf("%-8s %-30s %-8s %s\n", "SERVICE", "USE CASE", "SCORE", "MATCHED TERMS")
			fmt.Println(strings.Repeat("-", 90))
			for _, m := range matches {
				title := m.UseCaseTitle
				if len(title) > 30 {
					title = title[:27] + "..."
				}
				terms := strings.Join(m.MatchedTerms, ", ")
				if len(terms) > 30 {
					terms = terms[:27] + "..."
				}
				fmt.Printf("%-8s %-30s %-8.3f %s\n", m.Service, title, m.Score, terms)
			}

			// Service summary
			svcScores := planner.MatchLeadToServices(matches)
			fmt.Printf("\nService scores:\n")
			for svc, score := range svcScores {
				fmt.Printf("  %s: %.3f\n", svc, score)
			}

			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().StringVar(&lens, "lens", "finance", "Mission lens: tech or finance")
	cmd.Flags().IntVar(&topK, "top", 5, "Max matches to return")
	cmd.Flags().Float64Var(&threshold, "threshold", 0.3, "Min cosine similarity score")
	cmd.Flags().StringVar(&text, "text", "", "Ad-hoc text to match (instead of lead_id)")
	cmd.Flags().StringVar(&mission, "mission", "", "Path to mission.js (auto-detect if omitted)")
	return cmd
}

// ---- prospect plan ----

func cmdProspectPlan(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		asJSON   bool
		output   string
		split    bool
		schema   string
		lens     string
		mission  string
		live      bool
		interview bool
		problem   string
		solution  string
		entity    string
		crawlURL  string
	)

	cmd := &cobra.Command{
		Use:   "plan [investigation_id]",
		Short: "Run lagrangian planner on investigation findings → requirements",
		Long: `Pipe investigation results through the full lagrangian solver to generate
structured requirements with mathematical provenance.

Fetches the investigation from the API, converts findings to mission-like text,
runs the full pipeline (triples → tensor → Tucker → coordinates → graph → tools → requirements),
and outputs requirements.md + architecture.md.

Use --live for interactive mode: provide problem/solution text directly instead of
an investigation ID. Ideal for live client meetings with no API dependency.`,
		Annotations: map[string]string{"tier": "pro", "audit": "1", "gate": "prospect"},
		Args:        cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var (
				ctx             *planner.ProspectContext
				investigationID string
				token           string
			)

			if live {
				// --- Live mode: collect inputs from flags or TUI prompts ---
				var err error
				if entity == "" {
					entity, err = tui.TextInput("Entity or company name: ")
					if err != nil {
						return err
					}
				}
				if problem == "" {
					problem, err = tui.TextInput("Describe the problem: ")
					if err != nil {
						return err
					}
				}
				if solution == "" {
					solution, err = tui.TextInput("Describe the ideal solution: ")
					if err != nil {
						return err
					}
				}
				if problem == "" {
					return fmt.Errorf("problem description is required")
				}

				// Interview loop: structured discovery of constraints, edge cases, stakeholders
				var interviewConstraints, interviewEdgeCases, interviewStakeholders []string
				if interview {
					var iErr error
					interviewConstraints, interviewEdgeCases, interviewStakeholders, iErr = runInterviewLoop(entity, problem, solution)
					if iErr != nil {
						return fmt.Errorf("interview: %w", iErr)
					}
				}

				// Crawl URL for entity context enrichment
				var crawledBody string
				if crawlURL != "" {
					fmt.Printf("Crawling %s...\n", crawlURL)
					crawlTitle, crawlBody, crawlErr := web.FetchAndExtractText(crawlURL)
					if crawlErr != nil {
						fmt.Printf("  Warning: crawl failed: %v\n", crawlErr)
					} else {
						fmt.Printf("  Extracted %d chars from %q\n", len(crawlBody), crawlTitle)
						crawledBody = crawlBody
						// Prepend to problem for richer TF-IDF matching
						problem = crawlBody + "\n\n" + problem
					}
				}

				// Load mission.js
				missionPath := mission
				if missionPath == "" {
					missionPath = findMissionFile()
				}
				if missionPath == "" {
					return fmt.Errorf("cannot find mission.js; use --mission to specify path")
				}
				services, err := planner.ParseMissionFile(missionPath)
				if err != nil {
					return fmt.Errorf("parse mission: %w", err)
				}

				// Synthesize ProspectContext from text
				ctx = planner.ProspectContextFromText(entity, problem, solution, services, lens)
				if crawledBody != "" {
					ctx.CrawledText = crawledBody
				}

				// Attach interview results to context
				if interview {
					ctx.Constraints = interviewConstraints
					ctx.EdgeCases = interviewEdgeCases
					ctx.Stakeholders = interviewStakeholders
				}

				fmt.Printf("Matched %d services from text\n", len(ctx.ServiceScores))
				for svc, score := range ctx.ServiceScores {
					fmt.Printf("  %s: %.2f\n", svc, score)
				}

				// Run pipeline
				return runPlanPipeline(ctx, services, lens, schema, output, split, asJSON, "", "", cmd, cfg)
			}

			// --- API mode: require investigation_id ---
			if len(args) == 0 {
				return fmt.Errorf("investigation_id is required (use --live for interactive mode)")
			}

			var err error
			token, err = requireToken(st)
			if err != nil {
				return err
			}

			investigationID = args[0]

			// Fetch investigation
			fmt.Printf("Fetching investigation %s...\n", investigationID)
			invData, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin,
				"/v1/prospect/investigations/"+investigationID, token)
			if err != nil {
				return fmt.Errorf("fetch investigation: %w", err)
			}

			var inv struct {
				InvestigationID string  `json:"investigation_id"`
				LeadID          string  `json:"lead_id"`
				EntityName      string  `json:"entity_name"`
				VulnerabilityID string  `json:"vulnerability_id"`
				AggregateScore  float64 `json:"aggregate_score"`
				ClaudeSummary   *struct {
					Summary         string   `json:"summary"`
					Impact          string   `json:"impact"`
					Recommendations []string `json:"recommendations"`
				} `json:"claude_summary"`
				Steps []struct {
					Service        string   `json:"service"`
					Score          *float64 `json:"score"`
					Findings       []string `json:"findings"`
					Recommendation string   `json:"recommendation"`
				} `json:"steps"`
				Requirements []struct {
					Category    string `json:"category"`
					Description string `json:"description"`
				} `json:"requirements"`
			}
			if err := json.Unmarshal(invData, &inv); err != nil {
				return fmt.Errorf("parse investigation: %w", err)
			}

			// Fetch lead for description
			fmt.Printf("Fetching lead %s...\n", inv.LeadID)
			leadData, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin,
				"/v1/prospect/leads/"+inv.LeadID, token)
			if err != nil {
				return fmt.Errorf("fetch lead: %w", err)
			}

			var lead struct {
				Description   string `json:"description"`
				ClaudeSummary string `json:"claude_summary"`
				Severity      string `json:"severity"`
			}
			if err := json.Unmarshal(leadData, &lead); err != nil {
				return fmt.Errorf("parse lead: %w", err)
			}

			// Build ProspectContext
			ctx = &planner.ProspectContext{
				LeadID:          inv.LeadID,
				EntityName:      inv.EntityName,
				VulnerabilityID: inv.VulnerabilityID,
				Findings:        make(map[string]string),
				ServiceScores:   make(map[string]float64),
			}

			// Summary
			ctx.Summary = lead.Description + " " + lead.ClaudeSummary
			if inv.ClaudeSummary != nil {
				ctx.Summary += " " + inv.ClaudeSummary.Summary + " " + inv.ClaudeSummary.Impact
			}

			// Service scores and findings
			for _, step := range inv.Steps {
				if step.Score != nil {
					ctx.ServiceScores[step.Service] = *step.Score
				}
				ctx.Findings[step.Service] = strings.Join(step.Findings, "; ") + " " + step.Recommendation
			}

			// Requirements
			for _, r := range inv.Requirements {
				ctx.Requirements = append(ctx.Requirements, fmt.Sprintf("[%s] %s", r.Category, r.Description))
			}

			// Load mission.js
			missionPath := mission
			if missionPath == "" {
				missionPath = findMissionFile()
			}
			if missionPath == "" {
				return fmt.Errorf("cannot find mission.js; use --mission to specify path")
			}

			services, err := planner.ParseMissionFile(missionPath)
			if err != nil {
				return fmt.Errorf("parse mission: %w", err)
			}

			return runPlanPipeline(ctx, services, lens, schema, output, split, asJSON, investigationID, token, cmd, cfg)
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().StringVarP(&output, "output", "o", "", "Output directory (default: investigation_<id>)")
	cmd.Flags().BoolVar(&split, "split", false, "Write split output files (requirements.md, architecture.md, etc.)")
	cmd.Flags().StringVar(&schema, "schema", "finance", "Aggregation schema: default, finance, or minimal")
	cmd.Flags().StringVar(&lens, "lens", "finance", "Mission lens: tech or finance")
	cmd.Flags().StringVar(&mission, "mission", "", "Path to mission.js (auto-detect if omitted)")
	cmd.Flags().BoolVar(&live, "live", false, "Interactive mode — provide problem/solution text instead of investigation ID")
	cmd.Flags().StringVar(&problem, "problem", "", "Problem description (used with --live)")
	cmd.Flags().StringVar(&solution, "solution", "", "Solution description (used with --live)")
	cmd.Flags().StringVar(&entity, "entity", "", "Entity/company name for report context (used with --live)")
	cmd.Flags().StringVar(&crawlURL, "crawl", "", "URL to crawl for entity context enrichment (used with --live)")
	cmd.Flags().BoolVar(&interview, "interview", false, "Run structured interview loop before pipeline (used with --live)")
	return cmd
}

// runInterviewLoop runs a structured TUI interview to surface constraints,
// edge cases, and stakeholders. All loops terminate on empty input.
func runInterviewLoop(entity, problem, solution string) (constraints, edgeCases, stakeholders []string, err error) {
	fmt.Printf("\n--- Interview: %s ---\n", entity)
	fmt.Printf("Problem: %s\n", problem)
	if solution != "" {
		fmt.Printf("Solution: %s\n", solution)
	}
	fmt.Println()

	// 1. Sub-problems / constraints
	categories := []string{"Regulatory", "Scale", "Timeline", "Budget", "Security", "Done"}
	for {
		idx, sErr := tui.Select("Constraint category:", categories)
		if sErr != nil {
			return nil, nil, nil, sErr
		}
		if idx == len(categories)-1 { // "Done"
			break
		}
		detail, tErr := tui.TextInput(fmt.Sprintf("  %s constraint detail: ", categories[idx]))
		if tErr != nil {
			return nil, nil, nil, tErr
		}
		if detail == "" {
			break
		}
		constraints = append(constraints, fmt.Sprintf("[%s] %s", categories[idx], detail))
	}

	// 2. Edge cases
	fmt.Println("\nEdge cases — describe failure scenarios (empty to stop):")
	for {
		edge, eErr := tui.TextInput("  Failure scenario: ")
		if eErr != nil {
			return nil, nil, nil, eErr
		}
		if edge == "" {
			break
		}
		edgeCases = append(edgeCases, edge)
	}

	// 3. Integrations / stakeholders
	fmt.Println("\nExisting systems and stakeholders (empty to stop):")
	for {
		integration, iErr := tui.TextInput("  System/stakeholder: ")
		if iErr != nil {
			return nil, nil, nil, iErr
		}
		if integration == "" {
			break
		}
		stakeholders = append(stakeholders, integration)
	}

	fmt.Printf("\nInterview captured: %d constraints, %d edge cases, %d stakeholders\n\n",
		len(constraints), len(edgeCases), len(stakeholders))
	return constraints, edgeCases, stakeholders, nil
}

// runPlanPipeline runs the lagrangian planner and writes output artifacts.
// Shared by both --live and API-backed paths. If investigationID is non-empty,
// the plan is also stored via the API.
func runPlanPipeline(
	ctx *planner.ProspectContext,
	services []planner.MissionService,
	lens, schema, output string,
	split, asJSON bool,
	investigationID, token string,
	cmd *cobra.Command,
	cfg *config.Config,
) error {
	fmt.Println("Running lagrangian pipeline...")
	planCfg := planner.ProspectToPlanConfig(ctx, schema)
	result := planner.RunMissionPipeline(services, lens, planCfg)

	if result == nil {
		return fmt.Errorf("pipeline produced no result")
	}

	// Build requirements doc
	schemaObj := planner.LookupSchema(schema)
	doc := planner.BuildRequirementsDoc(result, schemaObj)

	// Re-score requirements by investigation service relevance
	doc = planner.FilterRequirementsByInvestigation(doc, ctx)
	quality := planner.ComputePlanQuality(doc, ctx, 1.0)
	fmt.Printf("Quality: congruence=%.2f coverage=%.2f specificity=%.2f\n",
		quality.CongruenceScore, quality.CoordinateCoverage, quality.RequirementSpecificity)

	fmt.Printf("Coordinates: %d  Requirements: %d\n",
		len(result.Coordinates), doc.Provenance.RequirementCount)

	if asJSON {
		b, _ := json.MarshalIndent(doc, "", "  ")
		fmt.Println(string(b))
		return nil
	}

	// Determine output directory
	outDir := output
	if outDir == "" {
		if investigationID != "" {
			outDir = fmt.Sprintf("investigation_%s", investigationID)
		} else {
			outDir = fmt.Sprintf("plan_%s", sanitizeFilename(ctx.EntityName))
		}
	}

	if split {
		if err := os.MkdirAll(outDir, 0755); err != nil {
			return fmt.Errorf("create output dir: %w", err)
		}

		// requirements.md
		reqMD := planner.FormatRequirementsMarkdown(doc, planCfg)
		if err := os.WriteFile(filepath.Join(outDir, "requirements.md"), []byte(reqMD), 0644); err != nil {
			return fmt.Errorf("write requirements.md: %w", err)
		}

		// architecture.md
		archMD := planner.FormatArchitectureMarkdown(doc, result.FeatureGraphs)
		if err := os.WriteFile(filepath.Join(outDir, "architecture.md"), []byte(archMD), 0644); err != nil {
			return fmt.Errorf("write architecture.md: %w", err)
		}

		// requirements.json
		reqJSON, _ := json.MarshalIndent(doc, "", "  ")
		if err := os.WriteFile(filepath.Join(outDir, "requirements.json"), reqJSON, 0644); err != nil {
			return fmt.Errorf("write requirements.json: %w", err)
		}

		// trajectory.json sidecar (BVP solver data)
		if result.Trajectory != nil {
			td := planner.TrajectoryResultToData(result.Trajectory, result.Coordinates)
			trajJSON, _ := json.MarshalIndent(td, "", "  ")
			_ = os.WriteFile(filepath.Join(outDir, "trajectory.json"), trajJSON, 0644)
		}

		// spec.json (PlanResult)
		specJSON, _ := json.MarshalIndent(result, "", "  ")
		if err := os.WriteFile(filepath.Join(outDir, "spec.json"), specJSON, 0644); err != nil {
			return fmt.Errorf("write spec.json: %w", err)
		}

		// prospect_context.json
		ctxJSON, _ := json.MarshalIndent(ctx, "", "  ")
		if err := os.WriteFile(filepath.Join(outDir, "prospect_context.json"), ctxJSON, 0644); err != nil {
			return fmt.Errorf("write prospect_context.json: %w", err)
		}

		// Per-coordinate markdown
		for i, coord := range doc.Coordinates {
			coordFile := fmt.Sprintf("coord_%d_%s.md", i, sanitizeFilename(coord.Name))
			coordMD := formatCoordinateMarkdown(coord)
			if err := os.WriteFile(filepath.Join(outDir, coordFile), []byte(coordMD), 0644); err != nil {
				return fmt.Errorf("write %s: %w", coordFile, err)
			}
		}

		fmt.Printf("Output written to %s/\n", outDir)
	} else {
		// Print requirements markdown to stdout
		fmt.Println(planner.FormatRequirementsMarkdown(doc, planCfg))
	}

	// Store plan via API if we have an investigation ID
	if investigationID != "" && token != "" {
		reqJSONBytes, _ := json.Marshal(doc)
		planPayload := map[string]interface{}{
			"investigation_id":   investigationID,
			"schema":             schema,
			"coordinates_count":  len(result.Coordinates),
			"requirements_count": doc.Provenance.RequirementCount,
			"requirements_json":  string(reqJSONBytes),
		}
		_, _ = util.ServicePost(cmd.Context(), cfg.APIOrigin,
			"/v1/prospect/investigations/"+investigationID+"/plan", token, planPayload)
	}

	return nil
}

// sanitizeFilename replaces non-alphanumeric chars with underscores.
func sanitizeFilename(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	return b.String()
}

// formatCoordinateMarkdown renders one coordinate's requirements as markdown.
func formatCoordinateMarkdown(coord planner.CoordinateRequirement) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("# %s\n\n", coord.DisplayName))
	b.WriteString(fmt.Sprintf("**Mass**: %.3f  **Damping**: %.3f\n\n", coord.Mass, coord.Damping))

	if len(coord.Tools) > 0 {
		b.WriteString("## Tools\n\n")
		for _, t := range coord.Tools {
			b.WriteString(fmt.Sprintf("- **%s** (%s): %s\n", t.Name, t.ToolType, t.Description))
		}
		b.WriteString("\n")
	}

	if len(coord.Items) > 0 {
		b.WriteString("## Requirements\n\n")
		for _, item := range coord.Items {
			b.WriteString(fmt.Sprintf("### %s\n\n", item.Title))
			b.WriteString(fmt.Sprintf("%s\n\n", item.Description))
			b.WriteString(fmt.Sprintf("- Tier: %d  Score: %.3f  Asset: %s\n", item.Tier, item.Score, item.AssetType))
			if len(item.DependsOn) > 0 {
				b.WriteString(fmt.Sprintf("- Depends on: %s\n", strings.Join(item.DependsOn, ", ")))
			}
			b.WriteString("\n")
		}
	}

	return b.String()
}

// ---- prospect feedback ----

func cmdProspectFeedback(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		asJSON bool
		limit  int
	)

	cmd := &cobra.Command{
		Use:   "feedback",
		Short: "Analyze plan quality and propose improved use-case rules",
		Long: `Analyze recent investigations and their plans to identify:
- Mismatches between investigation scores and semantic match scores
- Low-quality plans (low congruence score)
- Proposed new use_case_rules based on successful match patterns
- Matcher threshold suggestions`,
		Annotations: map[string]string{"tier": "pro", "gate": "prospect"},
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			// Fetch recent investigations
			params := url.Values{}
			if limit > 0 {
				params.Set("limit", fmt.Sprintf("%d", limit))
			}
			path := "/v1/prospect/investigations"
			if len(params) > 0 {
				path += "?" + params.Encode()
			}

			invData, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin, path, token)
			if err != nil {
				return fmt.Errorf("fetch investigations: %w", err)
			}

			var invList struct {
				Items []struct {
					InvestigationID string  `json:"investigation_id"`
					LeadID          string  `json:"lead_id"`
					EntityName      string  `json:"entity_name"`
					AggregateScore  float64 `json:"aggregate_score"`
				} `json:"items"`
			}
			if err := json.Unmarshal(invData, &invList); err != nil {
				return fmt.Errorf("parse investigations: %w", err)
			}

			// Load mission.js for matching
			missionPath := findMissionFile()
			var corpus *planner.Corpus
			if missionPath != "" {
				services, err := planner.ParseMissionFile(missionPath)
				if err == nil {
					corpus = planner.BuildCorpus(services, "finance")
				}
			}

			type feedbackItem struct {
				InvestigationID string  `json:"investigation_id"`
				EntityName      string  `json:"entity_name"`
				InvScore        float64 `json:"investigation_score"`
				MatchScore      float64 `json:"match_score"`
				Gap             float64 `json:"gap"`
				TopService      string  `json:"top_service"`
			}

			var mismatches []feedbackItem
			var proposals []map[string]interface{}

			for _, inv := range invList.Items {
				if corpus == nil {
					continue
				}

				// Fetch lead for text
				leadData, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin,
					"/v1/prospect/leads/"+inv.LeadID, token)
				if err != nil {
					continue
				}

				var lead struct {
					Description   string `json:"description"`
					ClaudeSummary string `json:"claude_summary"`
				}
				if json.Unmarshal(leadData, &lead) != nil {
					continue
				}

				matchText := inv.EntityName + " " + lead.Description + " " + lead.ClaudeSummary
				matches := planner.MatchTextToUseCases(matchText, corpus, 3, 0.1)
				maxMatch := 0.0
				topSvc := ""
				for _, m := range matches {
					if m.Score > maxMatch {
						maxMatch = m.Score
						topSvc = m.Service
					}
				}

				// Identify mismatches (high inv score + low match, or vice versa)
				invNorm := inv.AggregateScore / 100.0
				gap := invNorm - maxMatch
				if gap > 0.3 || gap < -0.3 {
					mismatches = append(mismatches, feedbackItem{
						InvestigationID: inv.InvestigationID,
						EntityName:      inv.EntityName,
						InvScore:        inv.AggregateScore,
						MatchScore:      maxMatch,
						Gap:             gap,
						TopService:      topSvc,
					})
				}

				// Propose rules for high-quality matches with consistent patterns
				if maxMatch > 0.5 && inv.AggregateScore > 70 {
					svcScores := planner.MatchLeadToServices(matches)
					svcs := make([]string, 0, len(svcScores))
					for s := range svcScores {
						svcs = append(svcs, s)
					}
					proposals = append(proposals, map[string]interface{}{
						"name":           fmt.Sprintf("auto_%s_%s", topSvc, sanitizeFilename(inv.EntityName)),
						"match_keywords": matchText[:min(100, len(matchText))],
						"services":       svcs,
						"confidence":     maxMatch,
						"evidence_lead":  inv.LeadID,
					})
				}
			}

			result := map[string]interface{}{
				"mismatches":      mismatches,
				"proposed_rules":  proposals,
				"investigations":  len(invList.Items),
				"corpus_docs":     0,
			}
			if corpus != nil {
				result["corpus_docs"] = corpus.NumDocs
			}

			if asJSON {
				b, _ := json.MarshalIndent(result, "", "  ")
				fmt.Println(string(b))
				return nil
			}

			fmt.Printf("Analyzed %d investigations (corpus: %d docs)\n\n", len(invList.Items), corpus.NumDocs)

			if len(mismatches) > 0 {
				fmt.Println("Mismatches (investigation score vs. semantic match):")
				fmt.Printf("%-38s %-20s %-8s %-8s %-8s %s\n", "INVESTIGATION", "ENTITY", "INV", "MATCH", "GAP", "TOP SVC")
				fmt.Println(strings.Repeat("-", 100))
				for _, m := range mismatches {
					name := m.EntityName
					if len(name) > 20 {
						name = name[:17] + "..."
					}
					fmt.Printf("%-38s %-20s %-8.1f %-8.3f %-8.3f %s\n",
						m.InvestigationID, name, m.InvScore, m.MatchScore, m.Gap, m.TopService)
				}
			} else {
				fmt.Println("No significant mismatches found")
			}

			if len(proposals) > 0 {
				fmt.Printf("\nProposed rules (%d):\n", len(proposals))
				for _, p := range proposals {
					fmt.Printf("  %s: services=%v confidence=%.3f\n",
						p["name"], p["services"], p["confidence"])
				}
			}

			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().IntVar(&limit, "limit", 20, "Max recent investigations to analyze")
	return cmd
}

// ---- prospect implement ----

func cmdProspectImplement(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		asJSON bool
	)

	cmd := &cobra.Command{
		Use:   "implement <investigation_id>",
		Short: "Generate implementation checklist from planner ToolSpecs",
		Long: `Load the investigation plan, extract all ToolSpecs, cross-reference against
existing haiphen-cli commands, and generate an implementation checklist showing
existing (done) vs missing (todo) CLI commands.`,
		Annotations: map[string]string{"tier": "free", "gate": "prospect"},
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			investigationID := args[0]

			// Fetch investigation plan
			planData, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin,
				"/v1/prospect/investigations/"+investigationID+"/plan", token)
			if err != nil {
				return fmt.Errorf("fetch plan: %w (run 'prospect plan %s' first?)", err, investigationID)
			}

			var plan struct {
				SpecJSON         string `json:"spec_json"`
				RequirementsJSON string `json:"requirements_json"`
			}
			if err := json.Unmarshal(planData, &plan); err != nil {
				return fmt.Errorf("parse plan: %w", err)
			}

			// Parse requirements doc from stored JSON
			var doc planner.RequirementsDoc
			if plan.RequirementsJSON != "" {
				if err := json.Unmarshal([]byte(plan.RequirementsJSON), &doc); err != nil {
					return fmt.Errorf("parse requirements JSON: %w", err)
				}
			}

			// Collect all ToolSpecs
			var allTools []planner.ToolSpec
			for _, coord := range doc.Coordinates {
				allTools = append(allTools, coord.Tools...)
			}

			if len(allTools) == 0 {
				fmt.Println("No ToolSpecs found in plan")
				return nil
			}

			// Cross-reference against existing commands
			existingCmds := getExistingCommands(cmd.Root())

			type checkItem struct {
				Name     string `json:"name"`
				Type     string `json:"tool_type"`
				Exists   bool   `json:"exists"`
				Coord    string `json:"coordinate"`
				Tier     int    `json:"tier"`
				DependsOn []string `json:"depends_on,omitempty"`
			}

			var items []checkItem
			existing := 0
			missing := 0

			for _, coord := range doc.Coordinates {
				for _, tool := range coord.Tools {
					exists := false
					if tool.ToolType == planner.ToolCLI {
						// Check against existing commands
						for _, ec := range existingCmds {
							if strings.Contains(strings.ToLower(ec), strings.ToLower(tool.Name)) {
								exists = true
								break
							}
						}
					}
					if exists {
						existing++
					} else {
						missing++
					}
					items = append(items, checkItem{
						Name:      tool.Name,
						Type:      string(tool.ToolType),
						Exists:    exists,
						Coord:     coord.Name,
						Tier:      tool.Tier,
						DependsOn: tool.DependsOn,
					})
				}
			}

			if asJSON {
				result := map[string]interface{}{
					"investigation_id": investigationID,
					"total_tools":      len(items),
					"existing":         existing,
					"missing":          missing,
					"items":            items,
				}
				b, _ := json.MarshalIndent(result, "", "  ")
				fmt.Println(string(b))
				return nil
			}

			fmt.Printf("Implementation checklist for investigation %s\n", investigationID)
			fmt.Printf("Total: %d tools  Existing: %d  Missing: %d\n\n", len(items), existing, missing)

			fmt.Printf("%-4s %-30s %-10s %-20s %-5s %s\n", "STAT", "TOOL", "TYPE", "COORDINATE", "TIER", "DEPENDS")
			fmt.Println(strings.Repeat("-", 100))

			for _, item := range items {
				stat := "[ ]"
				if item.Exists {
					stat = "[x]"
				}
				name := item.Name
				if len(name) > 30 {
					name = name[:27] + "..."
				}
				coord := item.Coord
				if len(coord) > 20 {
					coord = coord[:17] + "..."
				}
				deps := strings.Join(item.DependsOn, ", ")
				if len(deps) > 20 {
					deps = deps[:17] + "..."
				}
				fmt.Printf("%-4s %-30s %-10s %-20s %-5d %s\n",
					stat, name, item.Type, coord, item.Tier, deps)
			}

			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// getExistingCommands walks the cobra command tree and returns all command paths.
func getExistingCommands(root *cobra.Command) []string {
	var cmds []string
	var walk func(cmd *cobra.Command, prefix string)
	walk = func(cmd *cobra.Command, prefix string) {
		path := prefix
		if path != "" {
			path += " "
		}
		path += cmd.Name()
		if cmd.HasSubCommands() {
			for _, sub := range cmd.Commands() {
				walk(sub, path)
			}
		} else {
			cmds = append(cmds, path)
		}
	}
	walk(root, "")
	return cmds
}
