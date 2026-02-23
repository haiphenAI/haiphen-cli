package main

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/haiphen/haiphen-cli/internal/config"
	"github.com/haiphen/haiphen-cli/internal/network"
	"github.com/haiphen/haiphen-cli/internal/store"
	"github.com/haiphen/haiphen-cli/internal/util"
)

// ---- helpers ----

func requireToken(st store.Store) (string, error) {
	tok, err := st.LoadToken()
	if err != nil {
		return "", err
	}
	if tok == nil || strings.TrimSpace(tok.AccessToken) == "" {
		return "", fmt.Errorf("not logged in; run `haiphen login`")
	}
	return tok.AccessToken, nil
}

func printJSON(data []byte) {
	var pretty any
	if err := json.Unmarshal(data, &pretty); err != nil {
		fmt.Println(string(data))
		return
	}
	out, _ := json.MarshalIndent(pretty, "", "  ")
	fmt.Println(string(out))
}

func printOrJSON(data []byte, asJSON bool, humanFn func([]byte)) {
	if asJSON {
		printJSON(data)
		return
	}
	humanFn(data)
}

// ---- haiphen services (aggregate health) ----

func cmdServices(cfg *config.Config, st store.Store) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:         "services",
		Short:       "Check health of all Haiphen services",
		Annotations: map[string]string{"tier": "public"},
		RunE: func(cmd *cobra.Command, args []string) error {
			type result struct {
				Name   string `json:"name"`
				Origin string `json:"origin"`
				OK     bool   `json:"ok"`
				Ms     int64  `json:"ms"`
				Error  string `json:"error,omitempty"`
			}

			services := []struct {
				name   string
				origin string
			}{
				{"api", cfg.APIOrigin},
				{"secure", cfg.SecureOrigin},
				{"network", cfg.NetworkOrigin},
				{"graph", cfg.GraphOrigin},
				{"risk", cfg.RiskOrigin},
				{"causal", cfg.CausalOrigin},
				{"supply", cfg.SupplyOrigin},
			}

			results := make([]result, len(services))
			var wg sync.WaitGroup
			for i, svc := range services {
				wg.Add(1)
				go func(idx int, name, origin string) {
					defer wg.Done()
					start := time.Now()
					_, err := util.ServiceGet(cmd.Context(), origin, "/v1/health", "")
					ms := time.Since(start).Milliseconds()
					r := result{Name: name, Origin: origin, Ms: ms}
					if err != nil {
						r.OK = false
						r.Error = err.Error()
					} else {
						r.OK = true
					}
					results[idx] = r
				}(i, svc.name, svc.origin)
			}
			wg.Wait()

			if asJSON {
				out, _ := json.MarshalIndent(results, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Println("Haiphen Platform Status")
			fmt.Println(strings.Repeat("-", 50))
			for _, r := range results {
				status := "OK"
				if !r.OK {
					status = "FAIL"
				}
				fmt.Printf("  %-10s  %-6s  %4dms  %s\n", r.Name, status, r.Ms, r.Origin)
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// ---- haiphen metrics ----

func cmdMetrics(cfg *config.Config, st store.Store) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "metrics",
		Short: "Query trading metrics from the API",
	}

	// metrics kpis
	var kpisJSON bool
	var kpisDate string
	kpis := &cobra.Command{
		Use:         "kpis",
		Short:       "List KPI values",
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}
			path := "/v1/metrics/kpis"
			if kpisDate != "" {
				path += "?date=" + kpisDate
			}
			data, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin, path, token)
			if err != nil {
				return err
			}
			printOrJSON(data, kpisJSON, func(b []byte) {
				var out struct {
					Date  string `json:"date"`
					Items []struct {
						KPI   string `json:"kpi"`
						Value string `json:"value"`
					} `json:"items"`
				}
				if json.Unmarshal(b, &out) == nil {
					fmt.Printf("Date: %s\n\n", out.Date)
					for _, item := range out.Items {
						fmt.Printf("  %-40s %s\n", item.KPI, item.Value)
					}
				}
			})
			return nil
		},
	}
	kpis.Flags().BoolVar(&kpisJSON, "json", false, "Output as JSON")
	kpis.Flags().StringVar(&kpisDate, "date", "", "Date (YYYY-MM-DD)")

	// metrics series
	var seriesJSON bool
	var seriesKPI, seriesDate string
	var seriesLimit int
	series := &cobra.Command{
		Use:         "series",
		Short:       "Get time series for a KPI",
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if seriesKPI == "" {
				return fmt.Errorf("--kpi is required")
			}
			token, err := requireToken(st)
			if err != nil {
				return err
			}
			path := fmt.Sprintf("/v1/metrics/series?kpi=%s&limit=%d", seriesKPI, seriesLimit)
			if seriesDate != "" {
				path += "&date=" + seriesDate
			}
			data, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin, path, token)
			if err != nil {
				return err
			}
			printOrJSON(data, seriesJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	series.Flags().BoolVar(&seriesJSON, "json", false, "Output as JSON")
	series.Flags().StringVar(&seriesKPI, "kpi", "", "KPI name (required)")
	series.Flags().StringVar(&seriesDate, "date", "", "Date (YYYY-MM-DD)")
	series.Flags().IntVar(&seriesLimit, "limit", 100, "Max data points")

	// metrics assets
	var assetsJSON bool
	var assetsDate string
	assets := &cobra.Command{
		Use:         "assets",
		Short:       "List portfolio assets",
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}
			path := "/v1/metrics/portfolio-assets"
			if assetsDate != "" {
				path += "?date=" + assetsDate
			}
			data, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin, path, token)
			if err != nil {
				return err
			}
			printOrJSON(data, assetsJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	assets.Flags().BoolVar(&assetsJSON, "json", false, "Output as JSON")
	assets.Flags().StringVar(&assetsDate, "date", "", "Date (YYYY-MM-DD)")

	cmd.AddCommand(kpis, series, assets)
	return cmd
}

// ---- haiphen trades ----

func cmdTrades(cfg *config.Config, st store.Store) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "trades",
		Short: "Query live trades data",
	}

	// trades latest
	var latestJSON bool
	latest := &cobra.Command{
		Use:         "latest",
		Short:       "Show latest trading KPIs",
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin, "/v1/trades/latest", "")
			if err != nil {
				return err
			}
			printOrJSON(data, latestJSON, func(b []byte) {
				var out struct {
					Date string `json:"date"`
					Rows []struct {
						KPI   string `json:"kpi"`
						Value string `json:"value"`
					} `json:"rows"`
				}
				if json.Unmarshal(b, &out) == nil {
					fmt.Printf("Date: %s\n\n", out.Date)
					for _, r := range out.Rows {
						fmt.Printf("  %-40s %s\n", r.KPI, r.Value)
					}
				} else {
					printJSON(b)
				}
			})
			return nil
		},
	}
	latest.Flags().BoolVar(&latestJSON, "json", false, "Output as JSON")

	// trades dates
	var datesJSON bool
	dates := &cobra.Command{
		Use:         "dates",
		Short:       "List available trading dates",
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin, "/v1/trades/dates", "")
			if err != nil {
				return err
			}
			printOrJSON(data, datesJSON, func(b []byte) {
				var out struct {
					Dates []string `json:"dates"`
				}
				if json.Unmarshal(b, &out) == nil {
					fmt.Printf("Available dates (%d):\n", len(out.Dates))
					for _, d := range out.Dates {
						fmt.Printf("  %s\n", d)
					}
				} else {
					printJSON(b)
				}
			})
			return nil
		},
	}
	dates.Flags().BoolVar(&datesJSON, "json", false, "Output as JSON")

	cmd.AddCommand(latest, dates, cmdTradesRSS(cfg, st))
	return cmd
}

// ---- trades rss ----

func cmdTradesRSS(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		asJSON bool
		limit  int
	)

	cmd := &cobra.Command{
		Use:         "rss",
		Short:       "Display the RSS trading metrics feed",
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			token, _ := requireToken(st) // optional, endpoint may use API key

			data, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin, "/v1/rss/daily", token)
			if err != nil {
				// RSS endpoint uses API key auth; fall back to fetching multiple dates
				return fetchAndRenderMultiDay(cmd.Context(), cfg, token, asJSON, limit)
			}

			// data is XML; parse it
			if asJSON {
				items := parseRSSToJSON(data)
				if limit > 0 && len(items) > limit {
					items = items[:limit]
				}
				out, _ := json.MarshalIndent(items, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			items := parseRSSToJSON(data)
			if limit > 0 && len(items) > limit {
				items = items[:limit]
			}
			renderRSSItems(items)
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().IntVar(&limit, "limit", 7, "Maximum number of days to show")
	return cmd
}

type rssItem struct {
	Date    string `json:"date"`
	Title   string `json:"title"`
	PubDate string `json:"pub_date"`
	KPIs    []struct {
		KPI   string `json:"kpi"`
		Value string `json:"value"`
	} `json:"kpis,omitempty"`
}

func parseRSSToJSON(data []byte) []rssItem {
	// Simple XML parsing for RSS items
	type xmlItem struct {
		Title       string `xml:"title"`
		PubDate     string `xml:"pubDate"`
		GUID        string `xml:"guid"`
		Description string `xml:"description"`
	}
	type xmlChannel struct {
		Title string    `xml:"title"`
		Items []xmlItem `xml:"item"`
	}
	type xmlRSS struct {
		Channel xmlChannel `xml:"channel"`
	}

	var rss xmlRSS
	if err := xml.Unmarshal(data, &rss); err != nil {
		return nil
	}

	var items []rssItem
	for _, xi := range rss.Channel.Items {
		// Extract date from GUID like "haiphen-metrics:2026-02-23"
		date := ""
		if parts := strings.SplitN(xi.GUID, ":", 2); len(parts) == 2 {
			date = parts[1]
		}
		items = append(items, rssItem{
			Date:    date,
			Title:   xi.Title,
			PubDate: xi.PubDate,
		})
	}
	return items
}

func renderRSSItems(items []rssItem) {
	fmt.Println("Haiphen Trading Metrics — RSS Feed")
	fmt.Println(strings.Repeat("-", 50))
	fmt.Println()

	for _, item := range items {
		date := item.Date
		if date == "" {
			date = item.PubDate
		}
		fmt.Printf("  %s  %s\n", date, item.Title)
	}

	if len(items) > 0 {
		fmt.Printf("\n%d items\n", len(items))
	} else {
		fmt.Println("  No items available")
	}
}

// fetchAndRenderMultiDay is a fallback that fetches each day's data individually.
func fetchAndRenderMultiDay(ctx context.Context, cfg *config.Config, token string, asJSON bool, limit int) error {
	// Fetch available dates
	datesData, err := util.ServiceGet(ctx, cfg.APIOrigin, "/v1/trades/dates", "")
	if err != nil {
		return fmt.Errorf("fetch dates: %w", err)
	}

	var datesResp struct {
		Dates []string `json:"dates"`
	}
	if err := json.Unmarshal(datesData, &datesResp); err != nil {
		return fmt.Errorf("parse dates: %w", err)
	}

	dates := datesResp.Dates
	if limit > 0 && len(dates) > limit {
		dates = dates[:limit]
	}

	if asJSON {
		type dayEntry struct {
			Date string `json:"date"`
		}
		entries := make([]dayEntry, len(dates))
		for i, d := range dates {
			entries[i] = dayEntry{Date: d}
		}
		out, _ := json.MarshalIndent(entries, "", "  ")
		fmt.Println(string(out))
		return nil
	}

	fmt.Println("Haiphen Trading Metrics — Recent Dates")
	fmt.Println(strings.Repeat("-", 50))
	fmt.Println()
	for _, d := range dates {
		fmt.Printf("  %s\n", d)
	}
	if len(dates) > 0 {
		fmt.Printf("\n%d days\n", len(dates))
	}
	return nil
}

// ---- haiphen quota ----

func cmdQuota(cfg *config.Config, st store.Store) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:         "quota",
		Short:       "Show API quota status",
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}
			data, err := util.ServiceGet(cmd.Context(), cfg.APIOrigin, "/v1/quota/status", token)
			if err != nil {
				// Graceful fallback if endpoint doesn't exist
				if strings.Contains(err.Error(), "404") {
					fmt.Println("Quota endpoint not available yet.")
					return nil
				}
				return err
			}
			printOrJSON(data, asJSON, func(b []byte) {
				var out struct {
					Plan      string `json:"plan"`
					Remaining int    `json:"remaining"`
					Limit     int    `json:"limit"`
					ResetAt   string `json:"reset_at"`
				}
				if json.Unmarshal(b, &out) == nil {
					fmt.Printf("Plan:      %s\n", out.Plan)
					fmt.Printf("Remaining: %d / %d\n", out.Remaining, out.Limit)
					if out.ResetAt != "" {
						fmt.Printf("Resets:    %s\n", out.ResetAt)
					}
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

// ---- haiphen secure ----

func cmdSecure(cfg *config.Config, st store.Store) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "secure",
		Short: "Edge security scanning commands",
	}

	// secure scan
	var scanTarget, scanType string
	var scanJSON bool
	scan := &cobra.Command{
		Use:         "scan",
		Short:       "Initiate a security scan",
		Annotations: map[string]string{"tier": "pro"},
		Long:        "Initiate a security scan\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		RunE: func(cmd *cobra.Command, args []string) error {
			if scanTarget == "" {
				return fmt.Errorf("--target is required")
			}
			token, err := requireToken(st)
			if err != nil {
				return err
			}
			body := map[string]string{"target": scanTarget, "type": scanType}
			data, err := util.ServicePost(cmd.Context(), cfg.SecureOrigin, "/v1/secure/scan", token, body)
			if err != nil {
				return err
			}
			printOrJSON(data, scanJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	scan.Flags().StringVar(&scanTarget, "target", "", "Scan target (required)")
	scan.Flags().StringVar(&scanType, "type", "vulnerability", "Scan type: vulnerability, compliance, full")
	scan.Flags().BoolVar(&scanJSON, "json", false, "Output as JSON")

	// secure scans
	var scansJSON bool
	scans := &cobra.Command{
		Use:         "scans",
		Short:       "List recent scans",
		Annotations: map[string]string{"tier": "pro"},
		Long:        "List recent scans\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}
			data, err := util.ServiceGet(cmd.Context(), cfg.SecureOrigin, "/v1/secure/scans", token)
			if err != nil {
				return err
			}
			printOrJSON(data, scansJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	scans.Flags().BoolVar(&scansJSON, "json", false, "Output as JSON")

	// secure status
	var statusJSON bool
	status := &cobra.Command{
		Use:         "status",
		Short:       "Show service status",
		Annotations: map[string]string{"tier": "public"},
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := util.ServiceGet(cmd.Context(), cfg.SecureOrigin, "/v1/secure/status", "")
			if err != nil {
				return err
			}
			printOrJSON(data, statusJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	status.Flags().BoolVar(&statusJSON, "json", false, "Output as JSON")

	cmd.AddCommand(scan, scans, status)
	registerSecureSubcommands(cmd, cfg, st)
	return cmd
}

// ---- haiphen network ----

func cmdNetwork(cfg *config.Config, st store.Store) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "network",
		Short: "Network trace and protocol analysis",
	}

	// network trace
	var traceTarget, traceProtocol string
	var traceJSON bool
	trace := &cobra.Command{
		Use:         "trace",
		Short:       "Start a network trace",
		Annotations: map[string]string{"tier": "pro"},
		Long:        "Start a network trace\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		RunE: func(cmd *cobra.Command, args []string) error {
			if traceTarget == "" {
				return fmt.Errorf("--target is required")
			}
			token, err := requireToken(st)
			if err != nil {
				return err
			}
			body := map[string]string{"target": traceTarget, "protocol": traceProtocol}
			data, err := util.ServicePost(cmd.Context(), cfg.NetworkOrigin, "/v1/network/trace", token, body)
			if err != nil {
				return err
			}
			printOrJSON(data, traceJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	trace.Flags().StringVar(&traceTarget, "target", "", "Trace target (required)")
	trace.Flags().StringVar(&traceProtocol, "protocol", "modbus", "Protocol: modbus, opcua, mqtt")
	trace.Flags().BoolVar(&traceJSON, "json", false, "Output as JSON")

	// network traces
	var tracesJSON bool
	traces := &cobra.Command{
		Use:         "traces",
		Short:       "List recent traces",
		Annotations: map[string]string{"tier": "pro"},
		Long:        "List recent traces\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}
			data, err := util.ServiceGet(cmd.Context(), cfg.NetworkOrigin, "/v1/network/traces", token)
			if err != nil {
				return err
			}
			printOrJSON(data, tracesJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	traces.Flags().BoolVar(&tracesJSON, "json", false, "Output as JSON")

	// network protocols
	var protoJSON bool
	protocols := &cobra.Command{
		Use:         "protocols",
		Short:       "List supported protocols",
		Annotations: map[string]string{"tier": "public"},
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := util.ServiceGet(cmd.Context(), cfg.NetworkOrigin, "/v1/network/protocols", "")
			if err != nil {
				return err
			}
			printOrJSON(data, protoJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	protocols.Flags().BoolVar(&protoJSON, "json", false, "Output as JSON")

	// network decode — local protocol decoder
	var decodeFile, decodeProtocol string
	var decodeJSON bool
	decode := &cobra.Command{
		Use:         "decode",
		Short:       "Decode FIX/ITCH/OUCH messages from a file or stdin",
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if decodeFile == "" {
				return fmt.Errorf("--file is required")
			}
			data, err := os.ReadFile(decodeFile)
			if err != nil {
				return fmt.Errorf("reading file: %w", err)
			}

			var msgs []network.DecodedMessage
			switch strings.ToUpper(decodeProtocol) {
			case "FIX":
				r := network.NewFIXReassembler()
				msgs, err = r.Feed(data)
				if err != nil {
					return fmt.Errorf("FIX decode: %w", err)
				}
			case "ITCH":
				msgs, err = network.DecodeITCHStream(data)
				if err != nil {
					return fmt.Errorf("ITCH decode: %w", err)
				}
			case "AUTO", "":
				msg, _, decErr := network.DetectAndDecode(data)
				if decErr != nil {
					return fmt.Errorf("auto-detect: %w", decErr)
				}
				msgs = []network.DecodedMessage{msg}
			default:
				return fmt.Errorf("unsupported protocol: %s (use FIX, ITCH, or AUTO)", decodeProtocol)
			}

			if decodeJSON {
				out, _ := json.MarshalIndent(msgs, "", "  ")
				fmt.Println(string(out))
			} else {
				for i, m := range msgs {
					fmt.Printf("Message %d: %s %s\n", i+1, m.Protocol, m.MsgType)
					if m.SequenceNum >= 0 {
						fmt.Printf("  SeqNum: %d\n", m.SequenceNum)
					}
					for k, v := range m.Fields {
						fmt.Printf("  %-20s %s\n", k+":", v)
					}
					fmt.Println()
				}
			}
			return nil
		},
	}
	decode.Flags().StringVar(&decodeFile, "file", "", "Input file path (required)")
	decode.Flags().StringVar(&decodeProtocol, "protocol", "auto", "Protocol: FIX, ITCH, AUTO")
	decode.Flags().BoolVar(&decodeJSON, "json", false, "Output as JSON")

	// network pcap — read and analyze PCAP files locally
	var pcapFile string
	var pcapPort uint16
	var pcapProto string
	var pcapJSON bool
	pcap := &cobra.Command{
		Use:         "pcap",
		Short:       "Read and analyze PCAP/PCAPNG files",
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if pcapFile == "" {
				return fmt.Errorf("--file is required")
			}
			filter := &network.Filter{
				Port:     pcapPort,
				Protocol: strings.ToUpper(pcapProto),
			}
			pkts, err := network.ReadPackets(pcapFile, filter)
			if err != nil {
				return fmt.Errorf("reading pcap: %w", err)
			}

			if pcapJSON {
				type pktOut struct {
					TimestampNS int64  `json:"timestamp_ns"`
					SrcIP       string `json:"src_ip"`
					DstIP       string `json:"dst_ip"`
					SrcPort     uint16 `json:"src_port"`
					DstPort     uint16 `json:"dst_port"`
					Protocol    string `json:"protocol"`
					PayloadLen  int    `json:"payload_len"`
				}
				out := make([]pktOut, len(pkts))
				for i, p := range pkts {
					out[i] = pktOut{
						TimestampNS: p.TimestampNS,
						SrcIP:       p.SrcIP.String(),
						DstIP:       p.DstIP.String(),
						SrcPort:     p.SrcPort,
						DstPort:     p.DstPort,
						Protocol:    p.Protocol,
						PayloadLen:  len(p.Payload),
					}
				}
				b, _ := json.MarshalIndent(out, "", "  ")
				fmt.Println(string(b))
			} else {
				fmt.Printf("Packets: %d\n\n", len(pkts))
				for i, p := range pkts {
					fmt.Printf("#%-5d  %s  %s:%d -> %s:%d  %s  payload=%d bytes\n",
						i+1, p.Time().Format("15:04:05.000000"),
						p.SrcIP, p.SrcPort, p.DstIP, p.DstPort,
						p.Protocol, len(p.Payload))
					if i >= 99 {
						fmt.Printf("  ... (%d more packets)\n", len(pkts)-100)
						break
					}
				}
			}
			return nil
		},
	}
	pcap.Flags().StringVar(&pcapFile, "file", "", "PCAP/PCAPNG file path (required)")
	pcap.Flags().Uint16Var(&pcapPort, "port", 0, "Filter by port (0 = all)")
	pcap.Flags().StringVar(&pcapProto, "protocol", "", "Filter by protocol: TCP, UDP")
	pcap.Flags().BoolVar(&pcapJSON, "json", false, "Output as JSON")

	// network latency — local latency analysis
	var latencyJSON bool
	latency := &cobra.Command{
		Use:         "latency",
		Short:       "Analyze network latency from PCAP data",
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := util.ServiceGet(cmd.Context(), cfg.NetworkOrigin, "/v1/network/latency", "")
			if err != nil {
				// Fallback: show help about local usage.
				fmt.Println("Network latency analysis")
				fmt.Println()
				fmt.Println("Use 'haiphen network pcap --file <pcap> --port <port>' to read captures,")
				fmt.Println("then pipe through the protocol decoder for latency measurement.")
				return nil
			}
			printOrJSON(data, latencyJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	latency.Flags().BoolVar(&latencyJSON, "json", false, "Output as JSON")

	// network feeds — check feed health status
	var feedsJSON bool
	feeds := &cobra.Command{
		Use:         "feeds",
		Short:       "Check market data feed health status",
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := util.ServiceGet(cmd.Context(), cfg.NetworkOrigin, "/v1/network/feeds", "")
			if err != nil {
				fmt.Println("Feed health monitoring")
				fmt.Println()
				fmt.Println("The feed health monitor tracks:")
				fmt.Println("  - Sequence number gaps")
				fmt.Println("  - Stale prices (no update beyond threshold)")
				fmt.Println("  - Vendor SLA compliance")
				fmt.Println("  - Data feed gap detection")
				return nil
			}
			printOrJSON(data, feedsJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	feeds.Flags().BoolVar(&feedsJSON, "json", false, "Output as JSON")

	cmd.AddCommand(trace, traces, protocols, decode, pcap, latency, feeds)
	registerNetworkSubcommands(cmd, cfg, st)
	return cmd
}

// ---- haiphen graph ----

func cmdGraph(cfg *config.Config, st store.Store) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "graph",
		Short: "Knowledge graph queries and entity management",
	}

	// graph query
	var queryQ string
	var queryDepth int
	var queryJSON bool
	query := &cobra.Command{
		Use:         "query",
		Short:       "Query the knowledge graph",
		Annotations: map[string]string{"tier": "pro"},
		Long:        "Query the knowledge graph\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		RunE: func(cmd *cobra.Command, args []string) error {
			if queryQ == "" {
				return fmt.Errorf("--q is required")
			}
			token, err := requireToken(st)
			if err != nil {
				return err
			}
			body := map[string]any{"q": queryQ, "depth": queryDepth}
			data, err := util.ServicePost(cmd.Context(), cfg.GraphOrigin, "/v1/graph/query", token, body)
			if err != nil {
				return err
			}
			printOrJSON(data, queryJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	query.Flags().StringVar(&queryQ, "q", "", "Graph query (required)")
	query.Flags().IntVar(&queryDepth, "depth", 2, "Traversal depth")
	query.Flags().BoolVar(&queryJSON, "json", false, "Output as JSON")

	// graph entities
	var entitiesJSON bool
	entities := &cobra.Command{
		Use:         "entities",
		Short:       "List graph entities",
		Annotations: map[string]string{"tier": "pro"},
		Long:        "List graph entities\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}
			data, err := util.ServiceGet(cmd.Context(), cfg.GraphOrigin, "/v1/graph/entities", token)
			if err != nil {
				return err
			}
			printOrJSON(data, entitiesJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	entities.Flags().BoolVar(&entitiesJSON, "json", false, "Output as JSON")

	// graph schema
	var schemaJSON bool
	schema := &cobra.Command{
		Use:         "schema",
		Short:       "Show graph schema",
		Annotations: map[string]string{"tier": "public"},
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := util.ServiceGet(cmd.Context(), cfg.GraphOrigin, "/v1/graph/schema", "")
			if err != nil {
				return err
			}
			printOrJSON(data, schemaJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	schema.Flags().BoolVar(&schemaJSON, "json", false, "Output as JSON")

	// graph traverse
	var traverseRootID, traverseDirection string
	var traverseDepth int
	var traverseJSON bool
	traverse := &cobra.Command{
		Use:         "traverse",
		Short:       "Traverse the graph from a root entity",
		Annotations: map[string]string{"tier": "pro"},
		Long:        "Traverse the graph from a root entity\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		RunE: func(cmd *cobra.Command, args []string) error {
			if traverseRootID == "" {
				return fmt.Errorf("--root-id is required")
			}
			token, err := requireToken(st)
			if err != nil {
				return err
			}
			body := map[string]any{
				"root_id":   traverseRootID,
				"depth":     traverseDepth,
				"direction": traverseDirection,
			}
			data, err := util.ServicePost(cmd.Context(), cfg.GraphOrigin, "/v1/graph/query", token, body)
			if err != nil {
				return err
			}
			printOrJSON(data, traverseJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	traverse.Flags().StringVar(&traverseRootID, "root-id", "", "Root entity ID (required)")
	traverse.Flags().IntVar(&traverseDepth, "depth", 2, "Traversal depth (1-5)")
	traverse.Flags().StringVar(&traverseDirection, "direction", "both", "Direction: outbound, inbound, both")
	traverse.Flags().BoolVar(&traverseJSON, "json", false, "Output as JSON")

	// graph interlocks
	var interlocksPortfolio string
	var interlocksJSON bool
	interlocks := &cobra.Command{
		Use:         "interlocks",
		Short:       "Detect board interlocks across portfolio companies",
		Annotations: map[string]string{"tier": "pro"},
		Long:        "Detect shared directors/officers across portfolio companies\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		RunE: func(cmd *cobra.Command, args []string) error {
			if interlocksPortfolio == "" {
				return fmt.Errorf("--portfolio is required (comma-separated entity IDs)")
			}
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			ids := strings.Split(interlocksPortfolio, ",")
			for i := range ids {
				ids[i] = strings.TrimSpace(ids[i])
			}

			body := map[string]any{"company_ids": ids}
			data, err := util.ServicePost(cmd.Context(), cfg.GraphOrigin, "/v1/graph/interlocks", token, body)
			if err != nil {
				return err
			}
			printOrJSON(data, interlocksJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	interlocks.Flags().StringVar(&interlocksPortfolio, "portfolio", "", "Comma-separated company entity IDs (required)")
	interlocks.Flags().BoolVar(&interlocksJSON, "json", false, "Output as JSON")

	// graph ownership
	var ownershipTargetID string
	var ownershipMaxDepth int
	var ownershipMinPct float64
	var ownershipJSON bool
	ownership := &cobra.Command{
		Use:         "ownership",
		Short:       "Trace ownership chain to find Ultimate Beneficial Owner",
		Annotations: map[string]string{"tier": "pro"},
		Long:        "Recursive ownership traversal to discover UBO\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		RunE: func(cmd *cobra.Command, args []string) error {
			if ownershipTargetID == "" {
				return fmt.Errorf("--target-id is required")
			}
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			body := map[string]any{
				"target_id":         ownershipTargetID,
				"max_depth":         ownershipMaxDepth,
				"min_ownership_pct": ownershipMinPct,
			}
			data, err := util.ServicePost(cmd.Context(), cfg.GraphOrigin, "/v1/graph/ownership", token, body)
			if err != nil {
				return err
			}
			printOrJSON(data, ownershipJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	ownership.Flags().StringVar(&ownershipTargetID, "target-id", "", "Target entity ID (required)")
	ownership.Flags().IntVar(&ownershipMaxDepth, "max-depth", 5, "Maximum traversal depth")
	ownership.Flags().Float64Var(&ownershipMinPct, "min-pct", 5.0, "Minimum ownership percentage to traverse")
	ownership.Flags().BoolVar(&ownershipJSON, "json", false, "Output as JSON")

	// graph signals
	var signalsJSON bool
	signals := &cobra.Command{
		Use:         "signals",
		Short:       "List recent event signals from graph changes",
		Annotations: map[string]string{"tier": "pro"},
		Long:        "List trading signals generated from corporate events detected in the graph\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}
			data, err := util.ServiceGet(cmd.Context(), cfg.GraphOrigin, "/v1/graph/signals", token)
			if err != nil {
				return err
			}
			printOrJSON(data, signalsJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	signals.Flags().BoolVar(&signalsJSON, "json", false, "Output as JSON")

	cmd.AddCommand(query, entities, schema, traverse, interlocks, ownership, signals)
	registerGraphSubcommands(cmd, cfg, st)
	return cmd
}

// ---- haiphen risk ----

func cmdRisk(cfg *config.Config, st store.Store) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "risk",
		Short: "Risk analysis and assessment",
	}

	// risk assess
	var assessScenario string
	var assessJSON bool
	assess := &cobra.Command{
		Use:         "assess",
		Short:       "Run a risk assessment",
		Annotations: map[string]string{"tier": "pro"},
		Long:        "Run a risk assessment\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		RunE: func(cmd *cobra.Command, args []string) error {
			if assessScenario == "" {
				return fmt.Errorf("--scenario is required")
			}
			token, err := requireToken(st)
			if err != nil {
				return err
			}
			body := map[string]string{"scenario": assessScenario}
			data, err := util.ServicePost(cmd.Context(), cfg.RiskOrigin, "/v1/risk/assess", token, body)
			if err != nil {
				return err
			}
			printOrJSON(data, assessJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	assess.Flags().StringVar(&assessScenario, "scenario", "", "Risk scenario (required)")
	assess.Flags().BoolVar(&assessJSON, "json", false, "Output as JSON")

	// risk models
	var modelsJSON bool
	models := &cobra.Command{
		Use:         "models",
		Short:       "List available risk models",
		Annotations: map[string]string{"tier": "public"},
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := util.ServiceGet(cmd.Context(), cfg.RiskOrigin, "/v1/risk/models", "")
			if err != nil {
				return err
			}
			printOrJSON(data, modelsJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	models.Flags().BoolVar(&modelsJSON, "json", false, "Output as JSON")

	// risk assessments
	var assessmentsJSON bool
	assessments := &cobra.Command{
		Use:         "assessments",
		Short:       "List past assessments",
		Annotations: map[string]string{"tier": "pro"},
		Long:        "List past assessments\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}
			data, err := util.ServiceGet(cmd.Context(), cfg.RiskOrigin, "/v1/risk/assessments", token)
			if err != nil {
				return err
			}
			printOrJSON(data, assessmentsJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	assessments.Flags().BoolVar(&assessmentsJSON, "json", false, "Output as JSON")

	cmd.AddCommand(assess, models, assessments)
	registerRiskSubcommands(cmd, cfg, st)
	return cmd
}

// ---- haiphen causal ----

func cmdCausal(cfg *config.Config, st store.Store) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "causal",
		Short: "Causal chain and root cause analysis",
	}

	// causal analyze
	var analyzeEvents string
	var analyzeJSON bool
	analyze := &cobra.Command{
		Use:         "analyze",
		Short:       "Analyze causal chain from events",
		Annotations: map[string]string{"tier": "pro"},
		Long:        "Analyze causal chain from events\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		RunE: func(cmd *cobra.Command, args []string) error {
			if analyzeEvents == "" {
				return fmt.Errorf("--events is required (JSON array or file path)")
			}
			token, err := requireToken(st)
			if err != nil {
				return err
			}

			// Parse events as inline JSON array
			var events []any
			if err := json.Unmarshal([]byte(analyzeEvents), &events); err != nil {
				return fmt.Errorf("--events must be a valid JSON array: %w", err)
			}

			body := map[string]any{"events": events}
			data, err := util.ServicePost(cmd.Context(), cfg.CausalOrigin, "/v1/causal/analyze", token, body)
			if err != nil {
				return err
			}
			printOrJSON(data, analyzeJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	analyze.Flags().StringVar(&analyzeEvents, "events", "", "Events JSON array (required)")
	analyze.Flags().BoolVar(&analyzeJSON, "json", false, "Output as JSON")

	// causal analyses
	var analysesJSON bool
	analyses := &cobra.Command{
		Use:         "analyses",
		Short:       "List past analyses",
		Annotations: map[string]string{"tier": "pro"},
		Long:        "List past analyses\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}
			data, err := util.ServiceGet(cmd.Context(), cfg.CausalOrigin, "/v1/causal/analyses", token)
			if err != nil {
				return err
			}
			printOrJSON(data, analysesJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	analyses.Flags().BoolVar(&analysesJSON, "json", false, "Output as JSON")

	// causal timeline
	var timelineAnalysisID, timelineIncident, timelineFormat string
	var timelineJSON bool
	timeline := &cobra.Command{
		Use:         "timeline",
		Short:       "Build incident timeline from a causal analysis",
		Annotations: map[string]string{"tier": "pro"},
		Long:        "Build incident timeline from a causal analysis\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		RunE: func(cmd *cobra.Command, args []string) error {
			if timelineAnalysisID == "" {
				return fmt.Errorf("--analysis-id is required")
			}
			token, err := requireToken(st)
			if err != nil {
				return err
			}
			body := map[string]any{
				"analysis_id": timelineAnalysisID,
			}
			if timelineIncident != "" {
				body["incident_event_id"] = timelineIncident
			}
			if timelineFormat != "" {
				body["format"] = timelineFormat
			}
			data, err := util.ServicePost(cmd.Context(), cfg.CausalOrigin, "/v1/causal/timeline", token, body)
			if err != nil {
				return err
			}
			printOrJSON(data, timelineJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	timeline.Flags().StringVar(&timelineAnalysisID, "analysis-id", "", "Analysis ID (required)")
	timeline.Flags().StringVar(&timelineIncident, "incident", "", "Incident event ID (optional)")
	timeline.Flags().StringVar(&timelineFormat, "format", "json", "Output format: json, sec, finra, mifid_ii")
	timeline.Flags().BoolVar(&timelineJSON, "json", false, "Output as JSON")

	// causal cascade
	var cascadePrices string
	var cascadeJSON bool
	cascade := &cobra.Command{
		Use:         "cascade",
		Short:       "Detect cross-asset cascades from price data",
		Annotations: map[string]string{"tier": "pro"},
		Long:        "Detect cross-asset cascades from price data\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		RunE: func(cmd *cobra.Command, args []string) error {
			if cascadePrices == "" {
				return fmt.Errorf("--prices is required (JSON array of price points)")
			}
			token, err := requireToken(st)
			if err != nil {
				return err
			}
			var prices []any
			if err := json.Unmarshal([]byte(cascadePrices), &prices); err != nil {
				return fmt.Errorf("--prices must be a valid JSON array: %w", err)
			}
			body := map[string]any{"price_points": prices}
			data, err := util.ServicePost(cmd.Context(), cfg.CausalOrigin, "/v1/causal/cascade", token, body)
			if err != nil {
				return err
			}
			printOrJSON(data, cascadeJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	cascade.Flags().StringVar(&cascadePrices, "prices", "", "Price points JSON array (required)")
	cascade.Flags().BoolVar(&cascadeJSON, "json", false, "Output as JSON")

	// causal monitor
	var monitorPrices string
	var monitorJSON bool
	monitor := &cobra.Command{
		Use:         "monitor",
		Short:       "Monitor real-time causal propagation risk",
		Annotations: map[string]string{"tier": "pro"},
		Long:        "Monitor real-time causal propagation risk\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		RunE: func(cmd *cobra.Command, args []string) error {
			if monitorPrices == "" {
				return fmt.Errorf("--prices is required (JSON array of price points)")
			}
			token, err := requireToken(st)
			if err != nil {
				return err
			}
			var prices []any
			if err := json.Unmarshal([]byte(monitorPrices), &prices); err != nil {
				return fmt.Errorf("--prices must be a valid JSON array: %w", err)
			}
			body := map[string]any{"price_points": prices}
			data, err := util.ServicePost(cmd.Context(), cfg.CausalOrigin, "/v1/causal/propagation", token, body)
			if err != nil {
				return err
			}
			printOrJSON(data, monitorJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	monitor.Flags().StringVar(&monitorPrices, "prices", "", "Price points JSON array (required)")
	monitor.Flags().BoolVar(&monitorJSON, "json", false, "Output as JSON")

	cmd.AddCommand(analyze, analyses, timeline, cascade, monitor)
	registerCausalSubcommands(cmd, cfg, st)
	return cmd
}

// ---- haiphen supply ----

func cmdSupply(cfg *config.Config, st store.Store) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "supply",
		Short: "Supply chain intelligence",
	}

	// supply assess
	var supAssessSupplier string
	var supAssessJSON bool
	supAssess := &cobra.Command{
		Use:         "assess",
		Short:       "Assess a supplier's risk profile",
		Annotations: map[string]string{"tier": "pro"},
		Long:        "Assess a supplier's risk profile\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		RunE: func(cmd *cobra.Command, args []string) error {
			if supAssessSupplier == "" {
				return fmt.Errorf("--supplier is required")
			}
			token, err := requireToken(st)
			if err != nil {
				return err
			}
			body := map[string]string{"supplier": supAssessSupplier}
			data, err := util.ServicePost(cmd.Context(), cfg.SupplyOrigin, "/v1/supply/assess", token, body)
			if err != nil {
				return err
			}
			printOrJSON(data, supAssessJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	supAssess.Flags().StringVar(&supAssessSupplier, "supplier", "", "Supplier name (required)")
	supAssess.Flags().BoolVar(&supAssessJSON, "json", false, "Output as JSON")

	// supply suppliers
	var suppliersJSON bool
	suppliers := &cobra.Command{
		Use:         "suppliers",
		Short:       "List tracked suppliers",
		Annotations: map[string]string{"tier": "pro"},
		Long:        "List tracked suppliers\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}
			data, err := util.ServiceGet(cmd.Context(), cfg.SupplyOrigin, "/v1/supply/suppliers", token)
			if err != nil {
				return err
			}
			printOrJSON(data, suppliersJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	suppliers.Flags().BoolVar(&suppliersJSON, "json", false, "Output as JSON")

	// supply alerts
	var alertsJSON bool
	alerts := &cobra.Command{
		Use:         "alerts",
		Short:       "List supply chain alerts",
		Annotations: map[string]string{"tier": "pro"},
		Long:        "List supply chain alerts\n\nRequires: Pro plan or higher\nUpgrade: https://haiphen.io/#pricing",
		RunE: func(cmd *cobra.Command, args []string) error {
			token, err := requireToken(st)
			if err != nil {
				return err
			}
			data, err := util.ServiceGet(cmd.Context(), cfg.SupplyOrigin, "/v1/supply/alerts", token)
			if err != nil {
				return err
			}
			printOrJSON(data, alertsJSON, func(b []byte) { printJSON(b) })
			return nil
		},
	}
	alerts.Flags().BoolVar(&alertsJSON, "json", false, "Output as JSON")

	cmd.AddCommand(supAssess, suppliers, alerts)
	registerSupplySubcommands(cmd, cfg, st)
	return cmd
}
