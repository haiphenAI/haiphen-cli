package planner

import (
	"strings"
)

// normCLI extracts a short, meaningful identifier from a CLI command line.
// Unlike norm() which joins all words, this strips flags, paths, URLs,
// and compound commands to produce a concise tensor-friendly object name.
//
//	"haiphen secure scan --target ./package.json" → "haiphen_secure_scan"
//	"npx wrangler deploy -c wrangler.toml"        → "npx_wrangler_deploy"
//	"brew tap haiphenai/tap && brew install x"     → "brew_tap"
//	"curl -X POST https://api.example.com/..."     → "curl_post"
func normCLI(line string) string {
	// Strip inline comments
	if idx := strings.Index(line, " #"); idx >= 0 {
		line = line[:idx]
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return ""
	}

	// Split compound commands (&&, ;, |) and take first
	for _, sep := range []string{"&&", ";", "|"} {
		if idx := strings.Index(line, sep); idx > 0 {
			line = strings.TrimSpace(line[:idx])
		}
	}

	// Extract meaningful words — skip flags, paths, URLs, key=value
	words := strings.Fields(line)
	var meaningful []string
	for _, w := range words {
		lower := strings.ToLower(w)
		if strings.HasPrefix(lower, "-") {
			continue
		}
		if strings.HasPrefix(lower, "./") || strings.HasPrefix(lower, "/") {
			continue
		}
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			continue
		}
		if strings.Contains(lower, "=") {
			continue
		}
		if strings.Contains(lower, "/") {
			continue // repo paths like haiphenai/tap
		}
		meaningful = append(meaningful, lower)
	}

	// Cap at 3 words for conciseness
	if len(meaningful) > 3 {
		meaningful = meaningful[:3]
	}

	if len(meaningful) == 0 {
		return norm(line)
	}
	return strings.Join(meaningful, "_")
}

// normTail keeps only the last n underscore-delimited words from a normalized string.
// This makes objects more generic so they cluster across services:
//
//	"pre-deployment_security_gate" (n=2) → "security_gate"
//	"counterparty_default_modeling" (n=2) → "default_modeling"
//	"auto-scaling" (n=2) → "auto-scaling" (1 word, unchanged)
func normTail(s string, n int) string {
	parts := strings.Split(s, "_")
	if len(parts) <= n {
		return s
	}
	return strings.Join(parts[len(parts)-n:], "_")
}

// isKnownVerb returns true if the word is a recognized action verb.
// Checks both verbCanon keys and canonical verbs themselves.
func isKnownVerb(word string) bool {
	if _, ok := verbCanon[word]; ok {
		return true
	}
	for _, canon := range []string{"acquire", "transform", "enrich", "aggregate", "persist", "deliver"} {
		if word == canon {
			return true
		}
	}
	return false
}

// StructuredExtractionConfig controls the structured extraction bypass.
type StructuredExtractionConfig struct {
	Enabled           bool    // master switch (default: false)
	CLIConfidence     float64 // confidence for CLI snippet triples (default: 0.95)
	APIConfidence     float64 // confidence for API endpoint triples (default: 0.95)
	WebhookConfidence float64 // confidence for webhook event triples (default: 0.90)
	FeatureConfidence float64 // confidence for feature string triples (default: 0.85)
	UseCaseConfidence float64 // confidence for use case triples (default: 0.90)
	DeployConfidence  float64 // confidence for deploy command triples (default: 0.95)
	MaxVerbsPerUC     int     // max verbs extracted per use case (default: 3)
}

// DefaultStructuredExtractionConfig returns sensible defaults.
func DefaultStructuredExtractionConfig() StructuredExtractionConfig {
	return StructuredExtractionConfig{
		Enabled:           false,
		CLIConfidence:     0.95,
		APIConfidence:     0.95,
		WebhookConfidence: 0.90,
		FeatureConfidence: 0.85,
		UseCaseConfidence: 0.90,
		DeployConfidence:  0.95,
		MaxVerbsPerUC:     3,
	}
}

// structuredTag is the evidence prefix for structured extraction triples.
const structuredTag = "[STRUCT:"

// ExtractStructuredTriples generates triples from structured mission.js fields
// (CLI snippets, API endpoints, webhooks, features, deploy commands, use cases).
// Returns nil TripleSet if cfg.Enabled is false.
func ExtractStructuredTriples(
	services []MissionService, lens string, cfg StructuredExtractionConfig,
) (*TripleSet, map[string]*UseCaseMeta) {
	if !cfg.Enabled {
		return nil, nil
	}

	ts := &TripleSet{}
	metadata := make(map[string]*UseCaseMeta)

	for _, svc := range services {
		svcKey := svc.Key

		// Select lens-specific data
		var install MissionInstallPersona
		var integration MissionIntegration
		var lensData MissionLens
		var usecases []MissionUseCase

		switch lens {
		case "finance":
			install = svc.Installation.Finance
			integration = svc.Integration.Finance
			lensData = svc.Finance
			usecases = svc.UseCases.Finance
		default:
			install = svc.Installation.Tech
			integration = svc.Integration.Tech
			lensData = svc.Tech
			usecases = svc.UseCases.Tech
		}

		// CLI snippets → typed triples
		if install.Local.Snippet != "" {
			for _, line := range splitSnippetLines(install.Local.Snippet) {
				// Skip comment lines and curl commands (API extraction handles those)
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(strings.ToLower(trimmed), "curl ") {
					continue
				}
				verb, _ := parseCLISnippet(line)
				if verb == "" {
					verb = "run"
				}
				ts.Triples = append(ts.Triples, Triple{
					Service:    svcKey,
					Action:     verb,
					Output:     normCLI(line),
					Evidence:   structuredTag + "cli] " + line,
					Confidence: cfg.CLIConfidence,
				})
			}
		}

		// Cloud deploy commands → deploy triples
		if install.Cloud.Snippet != "" {
			for _, line := range splitSnippetLines(install.Cloud.Snippet) {
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(strings.ToLower(trimmed), "curl ") {
					continue
				}
				ts.Triples = append(ts.Triples, Triple{
					Service:    svcKey,
					Action:     "deploy",
					Output:     normCLI(line),
					Evidence:   structuredTag + "deploy] " + line,
					Confidence: cfg.DeployConfidence,
				})
			}
		}

		// API endpoint → typed triple
		if integration.API != "" {
			verb, ident := parseAPISnippet(integration.API)
			if verb == "" {
				verb = "call"
			}
			output := ident
			if output == "" {
				output = norm(integration.API)
			}
			ts.Triples = append(ts.Triples, Triple{
				Service:    svcKey,
				Action:     verb,
				Output:     norm(output),
				Evidence:   structuredTag + "api] " + integration.API,
				Confidence: cfg.APIConfidence,
			})
		}

		// Webhooks → emit triples
		for _, ev := range integration.WebhookEvents {
			ts.Triples = append(ts.Triples, Triple{
				Service:    svcKey,
				Action:     "emit",
				Output:     norm(ev),
				Evidence:   structuredTag + "webhook] " + ev,
				Confidence: cfg.WebhookConfidence,
			})
		}

		// Features → triples with inferred verb
		// normTail(1) keeps last word for maximum cross-service clustering
		// (features are descriptive modifiers; the terminal noun carries the concept)
		for _, f := range install.Local.Features {
			verb := inferAction(f)
			ts.Triples = append(ts.Triples, Triple{
				Service:    svcKey,
				Action:     verb,
				Output:     normTail(norm(f), 1),
				Evidence:   structuredTag + "feature] " + f,
				Confidence: cfg.FeatureConfidence,
			})
		}
		for _, f := range install.Cloud.Features {
			verb := inferAction(f)
			ts.Triples = append(ts.Triples, Triple{
				Service:    svcKey,
				Action:     verb,
				Output:     normTail(norm(f), 1),
				Evidence:   structuredTag + "feature] " + f,
				Confidence: cfg.FeatureConfidence,
			})
		}

		// Lens steps → triples
		for _, step := range lensData.Steps {
			verb := strings.ToLower(firstWord(step.Title))
			if verb == "" || !isKnownVerb(verb) {
				// firstWord may return a noun (e.g. "signals", "timeline", "portfolio")
				// Fall back to inferAction which searches for known verbs in the title
				verb = inferAction(step.Title)
			}
			ts.Triples = append(ts.Triples, Triple{
				Service:    svcKey,
				Action:     verb,
				Output:     normTail(norm(step.Title), 1),
				Evidence:   structuredTag + "step] " + step.Title,
				Confidence: cfg.FeatureConfidence,
			})
		}

		// Use cases → multi-verb triples
		for _, uc := range usecases {
			verbs := extractAllVerbs(uc.Solution)
			if len(verbs) == 0 {
				verbs = []string{"implement"}
			}
			if cfg.MaxVerbsPerUC > 0 && len(verbs) > cfg.MaxVerbsPerUC {
				verbs = verbs[:cfg.MaxVerbsPerUC]
			}

			ucOutput := normTail(norm(uc.Title), 3)
			for _, verb := range verbs {
				t := Triple{
					Service:    svcKey,
					Action:     verb,
					Output:     ucOutput,
					Evidence:   useCaseTag + uc.Title + "] " + uc.Solution,
					Confidence: cfg.UseCaseConfidence,
				}
				ts.Triples = append(ts.Triples, t)

				// Build metadata sidecar
				key := enrichedMetadataKey(t, uc.Title)
				if _, exists := metadata[key]; !exists {
					metadata[key] = &UseCaseMeta{
						Service:       svcKey,
						Title:         uc.Title,
						Problem:       uc.Problem,
						Solution:      uc.Solution,
						CLISnippet:    install.Local.Snippet,
						APISnippet:    integration.API,
						WebhookEvents: integration.WebhookEvents,
					}
				}
			}
		}
	}

	ts.computeDimensions()
	return ts, metadata
}

// extractAllVerbs returns ALL matching verbs from text, not just the first.
// Uses the same verb list as inferAction but returns all matches.
func extractAllVerbs(text string) []string {
	lower := strings.ToLower(text)
	var verbs []string
	seen := make(map[string]bool)

	for _, verb := range []string{
		"scan", "detect", "analyze", "monitor", "trace", "compute",
		"score", "classify", "evaluate", "generate", "deliver",
		"build", "deploy", "integrate", "validate", "extract",
	} {
		if strings.Contains(lower, verb) && !seen[verb] {
			verbs = append(verbs, verb)
			seen[verb] = true
		}
	}
	return verbs
}

// MergeTripleSets merges two TripleSets. For duplicate (Service, Action, Output)
// triples, keeps the one with higher confidence. Returns a new TripleSet.
func MergeTripleSets(a, b *TripleSet) *TripleSet {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}

	type tripleKey struct{ svc, act, out string }
	best := make(map[tripleKey]Triple)

	for _, t := range a.Triples {
		k := tripleKey{t.Service, t.Action, t.Output}
		if existing, ok := best[k]; !ok || t.Confidence > existing.Confidence {
			best[k] = t
		}
	}
	for _, t := range b.Triples {
		k := tripleKey{t.Service, t.Action, t.Output}
		if existing, ok := best[k]; !ok || t.Confidence > existing.Confidence {
			best[k] = t
		}
	}

	merged := &TripleSet{}
	for _, t := range best {
		merged.Triples = append(merged.Triples, t)
	}
	merged.computeDimensions()
	return merged
}

// genericStructuredVerbs are verbs that appear in almost every service's
// structured output (CLI deploy, webhook emit, fallback "run"/"call"/"implement").
// Including these in the tensor homogenizes service action profiles, collapsing
// Tucker HOSVD to 1-2 coordinates.
var genericStructuredVerbs = map[string]bool{
	"deploy":    true,
	"emit":      true,
	"run":       true,
	"call":      true,
	"implement": true,
}

// FilterDifferentiatedStructured returns a new TripleSet containing only
// structured triples whose verb is NOT in the generic blocklist AND has
// a recognized embedding (in verbVectors, verbCanon, or BestCanon > 0.5).
// Returns nil if no triples pass the filter or input is nil.
func FilterDifferentiatedStructured(structured *TripleSet) *TripleSet {
	if structured == nil || len(structured.Triples) == 0 {
		return nil
	}

	verbs := NewPrecomputedVerbEmbeddings()
	var kept []Triple

	for _, t := range structured.Triples {
		verb := strings.ToLower(t.Action)

		// Block generic verbs
		if genericStructuredVerbs[verb] {
			continue
		}

		// Accept if verb is in embedding table or canon map
		if _, ok := verbVectors[verb]; ok {
			kept = append(kept, t)
			continue
		}
		if _, ok := verbCanon[verb]; ok {
			kept = append(kept, t)
			continue
		}

		// Accept if verb has a good canonical match via embeddings
		if _, sim := verbs.BestCanon(verb, 0.5); sim > 0 {
			kept = append(kept, t)
			continue
		}
	}

	if len(kept) == 0 {
		return nil
	}

	result := &TripleSet{Triples: kept}
	result.computeDimensions()
	return result
}
