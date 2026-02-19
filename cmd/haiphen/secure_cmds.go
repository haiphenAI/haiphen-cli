package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/haiphen/haiphen-cli/internal/config"
	"github.com/haiphen/haiphen-cli/internal/secure"
	"github.com/haiphen/haiphen-cli/internal/store"
)

// cmdSecureSBOM adds `secure sbom-scan` — local SBOM scanning via multi-source CVE correlation.
func cmdSecureSBOM(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		ecosystem string
		asJSON    bool
	)

	cmd := &cobra.Command{
		Use:         "sbom-scan [packages...]",
		Short:       "Scan SBOM packages for CVEs (local multi-source)",
		Long:        "Scan packages against NVD, OSV, and GitHub Advisory databases.\nExample: haiphen secure sbom-scan --ecosystem npm redis@6.2.19 express@4.18.0",
		Annotations: map[string]string{"tier": "free"},
		Args:        cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			scanner := secure.NewScanner()
			var pkgs []secure.Package
			for _, arg := range args {
				parts := strings.SplitN(arg, "@", 2)
				name := parts[0]
				version := ""
				if len(parts) > 1 {
					version = parts[1]
				}
				pkgs = append(pkgs, secure.Package{
					Name:      name,
					Version:   version,
					Ecosystem: ecosystem,
				})
			}

			report, err := scanner.ScanSBOM(cmd.Context(), pkgs)
			if err != nil {
				return err
			}

			if asJSON {
				out, _ := json.MarshalIndent(report, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			if len(report.Matches) == 0 {
				fmt.Println("No vulnerabilities found.")
				return nil
			}

			fmt.Printf("Found %d vulnerabilities:\n\n", len(report.Matches))
			for _, m := range report.Matches {
				fmt.Printf("  %s  CVSS: %.1f  %-8s  Source: %s\n",
					m.CVEID, m.CVSS, m.Severity, m.Source)
				if m.AffectedRange != "" {
					fmt.Printf("    Affected: %s\n", m.AffectedRange)
				}
				if m.FixedVersion != "" {
					fmt.Printf("    Fix: %s\n", m.FixedVersion)
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&ecosystem, "ecosystem", "npm", "Package ecosystem (npm, PyPI, Go, etc.)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdSecureExploit adds `secure exploit-score` — exploitability scoring.
func cmdSecureExploit(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		ecosystem string
		asJSON    bool
	)

	cmd := &cobra.Command{
		Use:         "exploit-score [packages...]",
		Short:       "Score package vulnerabilities for exploitability (CISA KEV, EPSS)",
		Long:        "Scan packages and enrich with CISA KEV, EPSS scores, and public exploit data.\nFormula: risk = CVSS * (1 + 2*in_KEV + EPSS + has_public_exploit)",
		Annotations: map[string]string{"tier": "free"},
		Args:        cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			scanner := secure.NewScanner()
			scorer := secure.NewExploitabilityScorer()

			var pkgs []secure.Package
			for _, arg := range args {
				parts := strings.SplitN(arg, "@", 2)
				name := parts[0]
				version := ""
				if len(parts) > 1 {
					version = parts[1]
				}
				pkgs = append(pkgs, secure.Package{
					Name:      name,
					Version:   version,
					Ecosystem: ecosystem,
				})
			}

			report, err := scanner.ScanSBOM(cmd.Context(), pkgs)
			if err != nil {
				return err
			}
			if len(report.Matches) == 0 {
				fmt.Println("No vulnerabilities found.")
				return nil
			}

			contexts, err := scorer.ScoreMatches(cmd.Context(), report.Matches)
			if err != nil {
				return err
			}

			if asJSON {
				out, _ := json.MarshalIndent(contexts, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Exploitability scores for %d vulnerabilities:\n\n", len(contexts))
			for _, ec := range contexts {
				kevStr := "No"
				if ec.InCISAKEV {
					kevStr = "YES"
				}
				pocStr := "No"
				if ec.HasPublicExploit {
					pocStr = "Yes"
				}
				fmt.Printf("  %s  CVSS: %.1f  Risk: %.1f (%s)\n",
					ec.CVEID, ec.CVSS, ec.CompositeRisk, ec.RiskLevel)
				fmt.Printf("    KEV: %s  EPSS: %.2f%%  Exploit: %s\n",
					kevStr, ec.EPSSScore*100, pocStr)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&ecosystem, "ecosystem", "npm", "Package ecosystem")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdSecureCompliance adds `secure compliance` — compliance framework mapping.
func cmdSecureCompliance(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		ecosystem  string
		frameworks string
		asJSON     bool
	)

	cmd := &cobra.Command{
		Use:         "compliance [packages...]",
		Short:       "Map vulnerabilities to compliance frameworks (PCI-DSS, SOC2, SEC 15c3-5)",
		Long:        "Scan packages and map findings to regulatory compliance violations with SLA assignments.",
		Annotations: map[string]string{"tier": "pro"},
		Args:        cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			scanner := secure.NewScanner()
			scorer := secure.NewExploitabilityScorer()
			engine := secure.NewComplianceEngine()

			var pkgs []secure.Package
			for _, arg := range args {
				parts := strings.SplitN(arg, "@", 2)
				name := parts[0]
				version := ""
				if len(parts) > 1 {
					version = parts[1]
				}
				pkgs = append(pkgs, secure.Package{
					Name:      name,
					Version:   version,
					Ecosystem: ecosystem,
				})
			}

			report, err := scanner.ScanSBOM(cmd.Context(), pkgs)
			if err != nil {
				return err
			}
			if len(report.Matches) == 0 {
				fmt.Println("No vulnerabilities found. All compliance checks pass.")
				return nil
			}

			contexts, _ := scorer.ScoreMatches(cmd.Context(), report.Matches)

			// Parse frameworks.
			var fws []secure.Framework
			if frameworks != "" {
				for _, f := range strings.Split(frameworks, ",") {
					fws = append(fws, secure.Framework(strings.TrimSpace(f)))
				}
			} else {
				fws = secure.DefaultFinancialFrameworks()
			}

			compReport := engine.Evaluate(report.Matches, contexts, fws)

			if asJSON {
				out, _ := json.MarshalIndent(compReport, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Compliance Report (%d violations)\n", compReport.TotalViolations)
			fmt.Println(strings.Repeat("-", 60))
			fmt.Printf("  Critical: %d  High: %d  Medium: %d  Low: %d\n\n",
				compReport.CriticalCount, compReport.HighCount,
				compReport.MediumCount, compReport.LowCount)

			for _, v := range compReport.Violations {
				fmt.Printf("  [%s] %s %s\n", v.Severity, v.Framework, v.ControlID)
				fmt.Printf("    %s\n", v.ControlName)
				fmt.Printf("    CVE: %s (CVSS %.1f)  SLA: %s\n\n", v.CVEID, v.CVSSScore, v.SLALabel)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&ecosystem, "ecosystem", "npm", "Package ecosystem")
	cmd.Flags().StringVar(&frameworks, "frameworks", "", "Comma-separated frameworks (default: PCI-DSS,SOC2,SEC-15c3-5)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdSecureGate adds `secure gate` — CI/CD pass/fail gate.
func cmdSecureGate(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		ecosystem  string
		policyFile string
		strict     bool
		systemType string
		asJSON     bool
	)

	cmd := &cobra.Command{
		Use:         "gate [packages...]",
		Short:       "CI/CD security gate: pass/fail based on policy",
		Long:        "Evaluate packages against a security gate policy.\nExit codes: 0=pass, 1=blocked, 2=warn.\nSupports --strict mode and custom --policy files.",
		Annotations: map[string]string{"tier": "pro"},
		Args:        cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			scanner := secure.NewScanner()
			scorer := secure.NewExploitabilityScorer()

			var pkgs []secure.Package
			for _, arg := range args {
				parts := strings.SplitN(arg, "@", 2)
				name := parts[0]
				version := ""
				if len(parts) > 1 {
					version = parts[1]
				}
				pkgs = append(pkgs, secure.Package{
					Name:      name,
					Version:   version,
					Ecosystem: ecosystem,
				})
			}

			report, err := scanner.ScanSBOM(cmd.Context(), pkgs)
			if err != nil {
				return err
			}

			contexts, _ := scorer.ScoreMatches(cmd.Context(), report.Matches)

			// Load policy.
			var policy *secure.GatePolicy
			if policyFile != "" {
				policy, err = secure.LoadPolicyFromFile(policyFile)
				if err != nil {
					return err
				}
			}

			engine := secure.NewGatePolicyEngine(policy)
			engine.SetStrict(strict)
			if systemType != "" {
				engine.SetSystemType(systemType)
			}

			verdict := engine.Evaluate(report.Matches, contexts, nil)

			if asJSON {
				out, _ := json.MarshalIndent(verdict, "", "  ")
				fmt.Println(string(out))
				os.Exit(verdict.ExitCode)
			}

			fmt.Println(verdict.Summary)
			fmt.Println()

			if len(verdict.Blocked) > 0 {
				fmt.Println("Blocked:")
				for _, b := range verdict.Blocked {
					fmt.Printf("  [BLOCK] %s\n", b.Reason)
				}
				fmt.Println()
			}

			if len(verdict.Warnings) > 0 {
				fmt.Println("Warnings:")
				for _, w := range verdict.Warnings {
					fmt.Printf("  [WARN]  %s\n", w.Reason)
				}
				fmt.Println()
			}

			if len(verdict.Overridden) > 0 {
				fmt.Println("Overrides:")
				for _, o := range verdict.Overridden {
					fmt.Printf("  [OVERRIDE] %s — %s (by %s)\n",
						o.CVEID, o.Justification, o.ApprovedBy)
				}
				fmt.Println()
			}

			os.Exit(verdict.ExitCode)
			return nil
		},
	}

	cmd.Flags().StringVar(&ecosystem, "ecosystem", "npm", "Package ecosystem")
	cmd.Flags().StringVar(&policyFile, "policy", "", "Path to YAML policy file")
	cmd.Flags().BoolVar(&strict, "strict", false, "Strict mode: warnings become blocks")
	cmd.Flags().StringVar(&systemType, "system-type", "", "System type for context-aware rules (e.g. financial)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdSecureVendor adds `secure vendor` — vendor security assessment.
func cmdSecureVendor(cfg *config.Config, st store.Store) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "vendor",
		Short: "Third-party vendor security assessment",
	}

	// secure vendor assess
	var assessJSON bool
	assess := &cobra.Command{
		Use:         "assess [vendor-name] [domain]",
		Short:       "Assess a vendor's security posture",
		Annotations: map[string]string{"tier": "pro"},
		Args:        cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			scanner := secure.NewScanner()
			scorer := secure.NewExploitabilityScorer()
			assessor := secure.NewVendorAssessor(scanner, scorer)

			assessment, err := assessor.AssessVendor(cmd.Context(), args[0], args[1])
			if err != nil {
				return err
			}

			if assessJSON {
				out, _ := json.MarshalIndent(assessment, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Vendor Assessment: %s (%s)\n", assessment.Vendor, assessment.Domain)
			fmt.Println(strings.Repeat("-", 50))
			fmt.Printf("  Overall Score: %.0f/100  Risk: %s\n\n", assessment.OverallScore, assessment.OverallRisk)

			fmt.Println("Dimensions:")
			for _, s := range assessment.Scores {
				fmt.Printf("  %-25s  %s  %.0f/100  %s\n",
					s.Dimension, s.Grade, s.Score, s.Details)
			}

			if len(assessment.Recommendations) > 0 {
				fmt.Println("\nRecommendations:")
				for _, r := range assessment.Recommendations {
					fmt.Printf("  - %s\n", r)
				}
			}
			return nil
		},
	}
	assess.Flags().BoolVar(&assessJSON, "json", false, "Output as JSON")

	// secure vendor compare
	var compareJSON bool
	compare := &cobra.Command{
		Use:         "compare [vendor1:domain1] [vendor2:domain2] ...",
		Short:       "Compare multiple vendors by security posture",
		Annotations: map[string]string{"tier": "pro"},
		Args:        cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			scanner := secure.NewScanner()
			scorer := secure.NewExploitabilityScorer()
			assessor := secure.NewVendorAssessor(scanner, scorer)

			vendors := make(map[string]string)
			for _, arg := range args {
				parts := strings.SplitN(arg, ":", 2)
				if len(parts) != 2 {
					return fmt.Errorf("vendor format: name:domain (got %q)", arg)
				}
				vendors[parts[0]] = parts[1]
			}

			comparison, err := assessor.CompareVendors(cmd.Context(), vendors)
			if err != nil {
				return err
			}

			if compareJSON {
				out, _ := json.MarshalIndent(comparison, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Vendor Comparison (%d vendors)\n", len(comparison.Rankings))
			fmt.Println(strings.Repeat("-", 50))
			for _, r := range comparison.Rankings {
				fmt.Printf("  #%d  %-20s  Score: %.0f  Risk: %s\n",
					r.Rank, r.Vendor, r.Score, r.Risk)
			}
			fmt.Printf("\nBest: %s\n", comparison.BestVendor)
			return nil
		},
	}
	compare.Flags().BoolVar(&compareJSON, "json", false, "Output as JSON")

	cmd.AddCommand(assess, compare)
	return cmd
}

// cmdSecureMonitor adds `secure monitor` — continuous compliance monitoring.
func cmdSecureMonitor(cfg *config.Config, st store.Store) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "monitor",
		Short: "Continuous compliance monitoring and drift detection",
	}

	// secure monitor check
	var checkBaseline, checkSource string
	var checkJSON bool
	check := &cobra.Command{
		Use:         "check [key=value ...]",
		Short:       "Check current infrastructure state against security baseline",
		Long:        "Compare control values against a security baseline.\nExample: haiphen secure monitor check --baseline redis protected-mode=yes requirepass=set",
		Annotations: map[string]string{"tier": "pro"},
		Args:        cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			// Parse controls from args.
			controls := make(map[string]string)
			for _, arg := range args {
				parts := strings.SplitN(arg, "=", 2)
				if len(parts) != 2 {
					return fmt.Errorf("control format: key=value (got %q)", arg)
				}
				controls[parts[0]] = parts[1]
			}

			// Select baseline.
			var baseline secure.SecurityBaseline
			switch strings.ToLower(checkBaseline) {
			case "redis":
				baseline = secure.RedisSecurityBaseline()
			case "kubernetes", "k8s":
				baseline = secure.KubernetesSecurityBaseline()
			case "tls":
				baseline = secure.TLSSecurityBaseline()
			default:
				return fmt.Errorf("unknown baseline: %s (options: redis, kubernetes, tls)", checkBaseline)
			}

			monitor := secure.NewContinuousMonitor([]secure.SecurityBaseline{baseline})

			snapshot := secure.InfraSnapshot{
				Controls: controls,
				Source:   checkSource,
			}

			report := monitor.CheckCompliance(snapshot)

			if checkJSON {
				out, _ := json.MarshalIndent(report, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			status := "COMPLIANT"
			if !report.Compliant {
				status = "DRIFTED"
			}
			fmt.Printf("Compliance: %s (%d/%d controls checked)\n\n",
				status, report.TotalChecked-report.TotalDrifted, report.TotalChecked)

			if len(report.Alerts) > 0 {
				fmt.Println("Drift alerts:")
				for _, a := range report.Alerts {
					fmt.Printf("  [%s] %s: %q -> %q (baseline: %q)\n",
						a.Severity, a.Control, a.Baseline, a.Current, a.BaselineName)
					fmt.Printf("    %s\n\n", a.Remediation)
				}
			}
			return nil
		},
	}
	check.Flags().StringVar(&checkBaseline, "baseline", "redis", "Security baseline (redis, kubernetes, tls)")
	check.Flags().StringVar(&checkSource, "source", "", "Source identifier")
	check.Flags().BoolVar(&checkJSON, "json", false, "Output as JSON")

	// secure monitor evidence
	var evidenceBaseline string
	var evidenceJSON bool
	evidence := &cobra.Command{
		Use:         "evidence [key=value ...]",
		Short:       "Generate audit-ready compliance evidence report",
		Annotations: map[string]string{"tier": "pro"},
		Args:        cobra.MinimumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			controls := make(map[string]string)
			for _, arg := range args {
				parts := strings.SplitN(arg, "=", 2)
				if len(parts) != 2 {
					return fmt.Errorf("control format: key=value (got %q)", arg)
				}
				controls[parts[0]] = parts[1]
			}

			var baseline secure.SecurityBaseline
			switch strings.ToLower(evidenceBaseline) {
			case "redis":
				baseline = secure.RedisSecurityBaseline()
			case "kubernetes", "k8s":
				baseline = secure.KubernetesSecurityBaseline()
			case "tls":
				baseline = secure.TLSSecurityBaseline()
			default:
				return fmt.Errorf("unknown baseline: %s", evidenceBaseline)
			}

			monitor := secure.NewContinuousMonitor([]secure.SecurityBaseline{baseline})
			report := monitor.GenerateEvidenceReport(secure.InfraSnapshot{
				Controls: controls,
			})

			if evidenceJSON {
				out, _ := json.MarshalIndent(report, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Compliance Evidence Report\n")
			fmt.Printf("Generated: %s\n", report.GeneratedAt)
			fmt.Printf("Snapshot Hash: %s\n", report.SnapshotHash)
			fmt.Printf("Compliance: %.1f%%\n\n", report.CompliancePct)

			for _, cc := range report.ControlChecks {
				statusMark := "PASS"
				if cc.Status == "drift" {
					statusMark = "DRIFT"
				} else if cc.Status == "missing" {
					statusMark = "MISS"
				}
				fmt.Printf("  [%5s] %-30s  Expected: %-15s  Actual: %s\n",
					statusMark, cc.ControlID, cc.Expected, cc.Actual)
			}
			return nil
		},
	}
	evidence.Flags().StringVar(&evidenceBaseline, "baseline", "redis", "Security baseline")
	evidence.Flags().BoolVar(&evidenceJSON, "json", false, "Output as JSON")

	cmd.AddCommand(check, evidence)
	return cmd
}

// registerSecureSubcommands wires the new secure subcommands into the secure parent.
func registerSecureSubcommands(secureCmd *cobra.Command, cfg *config.Config, st store.Store) {
	_ = context.Background // keep import
	secureCmd.AddCommand(
		cmdSecureSBOM(cfg, st),
		cmdSecureExploit(cfg, st),
		cmdSecureCompliance(cfg, st),
		cmdSecureGate(cfg, st),
		cmdSecureVendor(cfg, st),
		cmdSecureMonitor(cfg, st),
	)
}
