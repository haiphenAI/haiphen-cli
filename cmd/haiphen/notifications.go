package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/haiphen/haiphen-cli/internal/config"
	"github.com/haiphen/haiphen-cli/internal/notify"
	"github.com/haiphen/haiphen-cli/internal/store"
	"github.com/haiphen/haiphen-cli/internal/tui"
	"github.com/haiphen/haiphen-cli/internal/util"
)

func cmdNotifications(cfg *config.Config, st store.Store) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "notifications",
		Aliases: []string{"notif"},
		Short:   "Notification preferences and subscriptions",
	}

	cmd.AddCommand(
		cmdNotifPrefs(cfg, st),
		cmdNotifSubscriptions(cfg, st),
	)
	return cmd
}

// ---- notifications prefs ----

func cmdNotifPrefs(cfg *config.Config, st store.Store) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "prefs",
		Short: "Show notification preferences",
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			sp := tui.NewSpinner("Fetching notification preferences...")
			prefs, err := notify.FetchPrefs(cmd.Context(), cfg.APIOrigin, token)
			if err != nil {
				sp.Fail("Failed to fetch preferences")
				return err
			}
			sp.Stop()

			if asJSON {
				out, _ := json.MarshalIndent(prefs, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			tui.TableRow(os.Stdout, "Volume", prefs.Volume)
			tui.TableRow(os.Stdout, "Automation Mode", prefs.AutomationMode)
			tui.TableRow(os.Stdout, "Cooldown", fmt.Sprintf("%ds", prefs.CooldownSeconds))

			if prefs.SymbolsJSON != nil {
				tui.TableRow(os.Stdout, "Symbol Watchlist", *prefs.SymbolsJSON)
			} else {
				tui.TableRow(os.Stdout, "Symbol Watchlist", "(all)")
			}

			if prefs.PnlThresholdUSD != nil {
				tui.TableRow(os.Stdout, "PnL Threshold", fmt.Sprintf("$%.2f", *prefs.PnlThresholdUSD))
			} else {
				tui.TableRow(os.Stdout, "PnL Threshold", "(none)")
			}

			if prefs.DrawdownThresholdPct != nil {
				tui.TableRow(os.Stdout, "Drawdown Threshold", fmt.Sprintf("%.1f%%", *prefs.DrawdownThresholdPct))
			} else {
				tui.TableRow(os.Stdout, "Drawdown Threshold", "(none)")
			}

			if prefs.OpportunitySpikeCount != nil {
				tui.TableRow(os.Stdout, "Opp. Spike Count", fmt.Sprintf("%d", *prefs.OpportunitySpikeCount))
			} else {
				tui.TableRow(os.Stdout, "Opp. Spike Count", "(none)")
			}

			quietStart := "(none)"
			quietEnd := "(none)"
			if prefs.QuietStartUTC != nil {
				quietStart = *prefs.QuietStartUTC + " UTC"
			}
			if prefs.QuietEndUTC != nil {
				quietEnd = *prefs.QuietEndUTC + " UTC"
			}
			tui.TableRow(os.Stdout, "Quiet Hours", quietStart+" – "+quietEnd)

			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.AddCommand(cmdNotifPrefsSet(cfg, st))
	return cmd
}

// ---- notifications prefs set ----

func cmdNotifPrefsSet(cfg *config.Config, st store.Store) *cobra.Command {
	return &cobra.Command{
		Use:   "set",
		Short: "Update notification preferences interactively",
		Long:  "Update notification preferences interactively\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			// Fetch current prefs for context
			current, err := notify.FetchPrefs(cmd.Context(), cfg.APIOrigin, token)
			if err != nil {
				current = notify.DefaultPrefs()
			}

			fields := make(map[string]interface{})

			// Volume
			volumes := []string{"high", "medium", "low", "off"}
			currentIdx := 0
			for i, v := range volumes {
				if v == current.Volume {
					currentIdx = i
					break
				}
			}
			labels := make([]string, len(volumes))
			for i, v := range volumes {
				desc := ""
				switch v {
				case "high":
					desc = " (all events)"
				case "medium":
					desc = " (critical + important)"
				case "low":
					desc = " (critical only)"
				case "off":
					desc = " (disabled)"
				}
				mark := ""
				if i == currentIdx {
					mark = " [current]"
				}
				labels[i] = v + desc + mark
			}
			idx, err := tui.Select("  Notification volume:", labels)
			if err != nil {
				return nil
			}
			fields["volume"] = volumes[idx]

			// Quiet hours
			fmt.Println()
			setQuiet, err := tui.Confirm("  Set quiet hours?", current.QuietStartUTC != nil)
			if err != nil {
				return nil
			}
			if setQuiet {
				def := "22:00"
				if current.QuietStartUTC != nil {
					def = *current.QuietStartUTC
				}
				start, err := tui.TextInput(fmt.Sprintf("  Quiet start (HH:MM UTC) [%s]: ", def))
				if err != nil {
					return nil
				}
				if start == "" {
					start = def
				}
				fields["quiet_start_utc"] = start

				def = "06:00"
				if current.QuietEndUTC != nil {
					def = *current.QuietEndUTC
				}
				end, err := tui.TextInput(fmt.Sprintf("  Quiet end   (HH:MM UTC) [%s]: ", def))
				if err != nil {
					return nil
				}
				if end == "" {
					end = def
				}
				fields["quiet_end_utc"] = end
			} else {
				fields["quiet_start_utc"] = nil
				fields["quiet_end_utc"] = nil
			}

			// Symbols
			fmt.Println()
			setSym, err := tui.Confirm("  Filter by symbol watchlist?", current.SymbolsJSON != nil)
			if err != nil {
				return nil
			}
			if setSym {
				def := ""
				if current.SymbolsJSON != nil {
					def = *current.SymbolsJSON
				}
				raw, err := tui.TextInput(fmt.Sprintf("  Symbols (comma-separated) [%s]: ", def))
				if err != nil {
					return nil
				}
				if raw == "" && def != "" {
					fields["symbols_json"] = def
				} else if raw != "" {
					syms := strings.Split(raw, ",")
					var cleaned []string
					for _, s := range syms {
						s = strings.TrimSpace(strings.ToUpper(s))
						if s != "" {
							cleaned = append(cleaned, s)
						}
					}
					out, _ := json.Marshal(cleaned)
					fields["symbols_json"] = string(out)
				}
			} else {
				fields["symbols_json"] = nil
			}

			// Cooldown
			fmt.Println()
			cdDef := current.CooldownSeconds
			if cdDef < 60 {
				cdDef = 300
			}
			cdStr, err := tui.TextInput(fmt.Sprintf("  Cooldown seconds (min 60) [%d]: ", cdDef))
			if err != nil {
				return nil
			}
			if cdStr != "" {
				if v, parseErr := strconv.Atoi(cdStr); parseErr == nil && v >= 60 {
					fields["cooldown_seconds"] = v
				}
			}

			// Submit
			sp := tui.NewSpinner("Updating preferences...")
			if err := notify.UpdatePrefs(cmd.Context(), cfg.APIOrigin, token, fields); err != nil {
				sp.Fail("Update failed")
				return err
			}
			sp.Success("Notification preferences updated")

			return nil
		},
	}
}

// ---- notifications subscriptions ----

func cmdNotifSubscriptions(cfg *config.Config, st store.Store) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:     "subscriptions",
		Aliases: []string{"subs"},
		Short:   "List push notification subscriptions",
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			sp := tui.NewSpinner("Fetching subscriptions...")
			data, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin, "/v1/push/subscriptions", token)
			if err != nil {
				sp.Fail("Failed to fetch subscriptions")
				return err
			}
			sp.Stop()

			if asJSON {
				printJSON(data)
				return nil
			}

			var resp struct {
				OK   bool `json:"ok"`
				Subs []struct {
					ID        string `json:"id"`
					Platform  string `json:"platform"`
					Enabled   bool   `json:"enabled"`
					Events    string `json:"events"`
					CreatedAt string `json:"created_at"`
				} `json:"subscriptions"`
			}
			if err := json.Unmarshal(data, &resp); err != nil {
				printJSON(data)
				return nil
			}

			if len(resp.Subs) == 0 {
				fmt.Println("No push subscriptions")
				fmt.Println("  Subscribe via the mobile app or web push API")
				return nil
			}

			fmt.Printf("%-36s  %-10s  %-8s  %-20s  %s\n",
				"ID", "PLATFORM", "ENABLED", "EVENTS", "CREATED")
			fmt.Println(strings.Repeat("-", 90))

			for _, s := range resp.Subs {
				enabled := tui.C(tui.Green, "yes")
				if !s.Enabled {
					enabled = tui.C(tui.Red, "no")
				}
				events := s.Events
				if len(events) > 20 {
					events = events[:18] + ".."
				}
				created := s.CreatedAt
				if len(created) > 10 {
					created = created[:10]
				}
				fmt.Printf("%-36s  %-10s  %-8s  %-20s  %s\n",
					s.ID, s.Platform, enabled, events, created)
			}

			fmt.Printf("\n%d subscription(s)\n", len(resp.Subs))
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}
