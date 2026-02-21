package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/haiphen/haiphen-cli/internal/config"
	"github.com/haiphen/haiphen-cli/internal/network"
	"github.com/haiphen/haiphen-cli/internal/store"
)

// cmdNetworkSession adds `network session` — FIX session reconstruction from captured messages.
func cmdNetworkSession(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		file     string
		protocol string
		asJSON   bool
	)

	cmd := &cobra.Command{
		Use:   "session",
		Short: "Reconstruct FIX session state from captured messages",
		Long: `Reconstruct order book session state from packet capture or message log.
Tracks sequence numbers, heartbeats, gaps, and session lifecycle events.

Example: haiphen network session --file capture.fix`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if file == "" {
				return fmt.Errorf("--file is required")
			}
			data, err := os.ReadFile(file)
			if err != nil {
				return fmt.Errorf("reading file: %w", err)
			}

			// Decode messages from the file.
			reassembler := network.NewFIXReassembler()
			msgs, err := reassembler.Feed(data)
			if err != nil {
				return fmt.Errorf("decoding %s messages: %w", protocol, err)
			}

			// Reconstruct session from decoded messages.
			sr := network.NewSessionReconstructor()
			for _, m := range msgs {
				sr.ProcessMessage(m, "inbound")
			}

			state := sr.State()

			if asJSON {
				out, _ := json.MarshalIndent(state, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Session: %s -> %s (%s)\n", state.SenderCompID, state.TargetCompID, state.BeginString)
			fmt.Printf("Status:  %s\n", state.Status)
			fmt.Printf("SeqIn:   %d  SeqOut: %d\n", state.SeqIn, state.SeqOut)
			fmt.Printf("Messages: %d  Rejects: %d  Duplicates: %d\n",
				state.MessageCount, state.RejectCount, state.DuplicateCount)
			if len(state.Gaps) > 0 {
				fmt.Printf("\nSequence Gaps (%d):\n", len(state.Gaps))
				for _, g := range state.Gaps {
					fmt.Printf("  %s  %d -> %d (%d missing)\n",
						g.Direction, g.From, g.To, g.Count)
				}
			}
			if len(state.Timeline) > 0 {
				fmt.Printf("\nTimeline (last %d events):\n", min(10, len(state.Timeline)))
				end := len(state.Timeline)
				start := end - 10
				if start < 0 {
					start = 0
				}
				for _, ev := range state.Timeline[start:end] {
					fmt.Printf("  %s  %-15s  %s\n",
						ev.Timestamp.Format("15:04:05.000"), ev.EventType, ev.Detail)
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&file, "file", "", "Input file path (FIX message log or pcap)")
	cmd.Flags().StringVar(&protocol, "protocol", "FIX", "Protocol (FIX)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdNetworkHealth adds `network health` — market data feed health monitoring.
func cmdNetworkHealth(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		vendor          string
		staleThreshSec  int
		slaTarget       float64
		asJSON          bool
	)

	cmd := &cobra.Command{
		Use:   "health",
		Short: "Monitor market data feed health metrics",
		Long: `Track feed health including sequence gaps, stale prices, and SLA compliance.

Example: haiphen network health --vendor nasdaq --stale-threshold 60`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			fcfg := network.DefaultFeedHealthConfig()
			if staleThreshSec > 0 {
				fcfg.StaleThreshold = time.Duration(staleThreshSec) * time.Second
			}
			if slaTarget > 0 {
				fcfg.SLATarget = slaTarget
			}

			mon := network.NewFeedHealthMonitor(fcfg)

			// If vendor specified, show health status via API.
			if vendor != "" {
				health := mon.Health(vendor, time.Now())

				if asJSON {
					out, _ := json.MarshalIndent(health, "", "  ")
					fmt.Println(string(out))
					return nil
				}

				fmt.Printf("Feed Health: %s\n", health.Vendor)
				fmt.Println(strings.Repeat("-", 40))
				fmt.Printf("  Uptime:       %.2f%%\n", health.UptimePct)
				fmt.Printf("  SLA Status:   %s\n", health.SLAStatus)
				fmt.Printf("  Total Updates: %d\n", health.TotalUpdates)
				fmt.Printf("  Symbols:      %d\n", health.SymbolCount)
				if len(health.StaleSymbols) > 0 {
					fmt.Printf("  Stale:        %s\n", strings.Join(health.StaleSymbols, ", "))
				}
				if len(health.Gaps) > 0 {
					fmt.Printf("  Data Gaps:    %d\n", len(health.Gaps))
				}
				if len(health.SeqGaps) > 0 {
					fmt.Printf("  Seq Gaps:     %d\n", len(health.SeqGaps))
				}
				return nil
			}

			// Show all vendors.
			vendors := mon.Vendors()
			if len(vendors) == 0 {
				fmt.Println("No feed data recorded. Use the signal daemon to start monitoring.")
				fmt.Println()
				fmt.Println("The feed health monitor tracks:")
				fmt.Println("  - Sequence number gaps")
				fmt.Println("  - Stale prices (no update beyond threshold)")
				fmt.Println("  - Vendor SLA compliance")
				return nil
			}

			for _, v := range vendors {
				h := mon.Health(v, time.Now())
				fmt.Printf("%-15s  Uptime: %.2f%%  SLA: %s  Updates: %d\n",
					h.Vendor, h.UptimePct, h.SLAStatus, h.TotalUpdates)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&vendor, "vendor", "", "Vendor name to check")
	cmd.Flags().IntVar(&staleThreshSec, "stale-threshold", 30, "Stale price threshold in seconds")
	cmd.Flags().Float64Var(&slaTarget, "sla-target", 0, "SLA target percentage (e.g. 99.9)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdNetworkReassemble adds `network reassemble` — FIX protocol message reassembly.
func cmdNetworkReassemble(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		file   string
		asJSON bool
	)

	cmd := &cobra.Command{
		Use:   "reassemble",
		Short: "Reassemble FIX protocol messages from raw TCP segments",
		Long: `Parse raw TCP segment data and reassemble into complete FIX messages.
Handles fragmentation, out-of-order delivery, and partial messages.

Example: haiphen network reassemble --file segments.bin`,
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if file == "" {
				return fmt.Errorf("--file is required")
			}
			data, err := os.ReadFile(file)
			if err != nil {
				return fmt.Errorf("reading file: %w", err)
			}

			r := network.NewFIXReassembler()
			msgs, err := r.Feed(data)
			if err != nil {
				return fmt.Errorf("FIX reassembly: %w", err)
			}

			remaining := r.Remaining()

			if asJSON {
				result := map[string]any{
					"messages":        msgs,
					"remaining_bytes": remaining,
				}
				out, _ := json.MarshalIndent(result, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Reassembled %d FIX messages (%d bytes remaining in buffer)\n\n", len(msgs), remaining)
			for i, m := range msgs {
				fmt.Printf("Message %d: %s (seq %d)\n", i+1, m.MsgType, m.SequenceNum)
				for k, v := range m.Fields {
					fmt.Printf("  %-20s %s\n", k+":", v)
				}
				fmt.Println()
				if i >= 49 {
					fmt.Printf("  ... (%d more messages)\n", len(msgs)-50)
					break
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&file, "file", "", "Input file path (raw TCP segments)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdNetworkItch adds `network itch` — NASDAQ ITCH binary stream decoder.
func cmdNetworkItch(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		file   string
		limit  int
		asJSON bool
	)

	cmd := &cobra.Command{
		Use:   "itch",
		Short: "Decode NASDAQ ITCH binary protocol stream",
		Long: `Decode ITCH 5.0 binary market data messages from a file.
Supports all message types: system events, stock directory, trade, order, etc.

Example: haiphen network itch --file feed.itch --limit 100`,
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if file == "" {
				return fmt.Errorf("--file is required")
			}
			data, err := os.ReadFile(file)
			if err != nil {
				return fmt.Errorf("reading file: %w", err)
			}

			msgs, err := network.DecodeITCHStream(data)
			if err != nil {
				return fmt.Errorf("ITCH decode: %w", err)
			}

			if limit > 0 && len(msgs) > limit {
				msgs = msgs[:limit]
			}

			if asJSON {
				out, _ := json.MarshalIndent(msgs, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Decoded %d ITCH messages\n\n", len(msgs))
			for i, m := range msgs {
				fmt.Printf("Message %d: %s %s\n", i+1, m.Protocol, m.MsgType)
				if m.SequenceNum >= 0 {
					fmt.Printf("  SeqNum: %d\n", m.SequenceNum)
				}
				for k, v := range m.Fields {
					fmt.Printf("  %-20s %s\n", k+":", v)
				}
				fmt.Println()
				if i >= 99 {
					fmt.Printf("  ... (%d more messages)\n", len(msgs)-100)
					break
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&file, "file", "", "Input file path (ITCH binary)")
	cmd.Flags().IntVar(&limit, "limit", 0, "Maximum messages to decode (0 = all)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// registerNetworkSubcommands wires advanced network subcommands into the network parent.
func registerNetworkSubcommands(networkCmd *cobra.Command, cfg *config.Config, st store.Store) {
	networkCmd.AddCommand(
		cmdNetworkSession(cfg, st),
		cmdNetworkHealth(cfg, st),
		cmdNetworkReassemble(cfg, st),
		cmdNetworkItch(cfg, st),
	)
}
