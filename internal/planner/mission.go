package planner

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// ---- Mission data types (mirror mission.js SERVICES structure) ----

// MissionService is one entry in the SERVICES array.
type MissionService struct {
	Key          string                `json:"key"`
	ServiceID    string                `json:"serviceId"`
	Tech         MissionLens           `json:"tech"`
	Finance      MissionLens           `json:"finance"`
	UseCases     MissionUseCases       `json:"usecases"`
	Installation MissionInstallation   `json:"installation"`
	Integration  MissionIntegrationSet `json:"integration"`
}

// MissionLens holds the persona-specific intro (tech or finance).
type MissionLens struct {
	Name     string        `json:"name"`
	Eyebrow  string        `json:"eyebrow"`
	Problem  string        `json:"problem"`
	Solution string        `json:"solution"`
	Steps    []MissionStep `json:"steps"`
}

// MissionStep is one numbered step in the lens intro.
type MissionStep struct {
	Title string `json:"title"`
	Desc  string `json:"desc"`
}

// MissionUseCases holds per-lens use case arrays.
type MissionUseCases struct {
	Tech    []MissionUseCase `json:"tech"`
	Finance []MissionUseCase `json:"finance"`
}

// MissionUseCase is a single use case with title/problem/solution.
type MissionUseCase struct {
	Title    string `json:"title"`
	Problem  string `json:"problem"`
	Solution string `json:"solution"`
}

// MissionInstallation holds per-lens installation options.
type MissionInstallation struct {
	Tech    MissionInstallPersona `json:"tech"`
	Finance MissionInstallPersona `json:"finance"`
}

// MissionInstallPersona has cloud and local deployment targets.
type MissionInstallPersona struct {
	Cloud MissionInstallTarget `json:"cloud"`
	Local MissionInstallTarget `json:"local"`
}

// MissionInstallTarget describes one deployment method.
type MissionInstallTarget struct {
	Snippet  string   `json:"snippet"`
	Features []string `json:"features"`
}

// MissionIntegrationSet holds per-lens integration details.
type MissionIntegrationSet struct {
	Tech    MissionIntegration `json:"tech"`
	Finance MissionIntegration `json:"finance"`
}

// MissionIntegration describes API, webhooks, and channels for one lens.
type MissionIntegration struct {
	Headline      string   `json:"headline"`
	API           string   `json:"api"`
	WebhookEvents []string `json:"webhookEvents"`
}

// UseCaseMeta is the metadata sidecar attached to each source triple from mission ingestion.
type UseCaseMeta struct {
	Service       string   `json:"service"`
	Title         string   `json:"title"`
	Problem       string   `json:"problem"`
	Solution      string   `json:"solution"`
	CLISnippet    string   `json:"cli_snippet,omitempty"`
	APISnippet    string   `json:"api_snippet,omitempty"`
	WebhookEvents []string `json:"webhook_events,omitempty"`
}

// ---- Parsing ----

// ParseMissionFile runs the Node.js shim to extract SERVICES from mission.js.
func ParseMissionFile(missionPath string) ([]MissionService, error) {
	shimPath := findMissionShim()
	if shimPath == "" {
		return nil, fmt.Errorf("cannot find scripts/mission_to_json.js shim")
	}

	cmd := exec.Command("node", shimPath, missionPath)
	out, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("mission shim failed: %s\n%s", err, string(exitErr.Stderr))
		}
		return nil, fmt.Errorf("mission shim failed: %w (is Node.js installed?)", err)
	}

	var services []MissionService
	if err := json.Unmarshal(out, &services); err != nil {
		return nil, fmt.Errorf("decode mission JSON: %w", err)
	}
	return services, nil
}

// findMissionShim locates scripts/mission_to_json.js relative to this source file
// (development) or the executable (deployed binary).
func findMissionShim() string {
	// Try relative to this Go source file (development)
	_, thisFile, _, ok := runtime.Caller(0)
	if ok {
		// thisFile is internal/planner/mission.go → go up 2 to repo root
		root := filepath.Dir(filepath.Dir(filepath.Dir(thisFile)))
		candidate := filepath.Join(root, "scripts", "mission_to_json.js")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}

	// Try relative to executable
	if exe, err := os.Executable(); err == nil {
		root := filepath.Dir(exe)
		candidate := filepath.Join(root, "scripts", "mission_to_json.js")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}

	return ""
}

// ---- Triple + Metadata extraction ----

// useCaseTag is the prefix used to tag Evidence fields with use case context.
const useCaseTag = "[UC:"

// MissionToTriples converts structured mission data into triples + metadata.
// lens must be "tech" or "finance".
func MissionToTriples(services []MissionService, lens string) (*TripleSet, map[string]*UseCaseMeta) {
	merged := &TripleSet{}
	metadata := make(map[string]*UseCaseMeta)

	for _, svc := range services {
		// Select the correct lens for use cases
		var usecases []MissionUseCase
		switch lens {
		case "finance":
			usecases = svc.UseCases.Finance
		default: // "tech"
			usecases = svc.UseCases.Tech
		}

		// Select lens-specific integration data
		var integration MissionIntegration
		var installSnippet string
		var lensData MissionLens
		switch lens {
		case "finance":
			integration = svc.Integration.Finance
			installSnippet = svc.Installation.Finance.Local.Snippet
			lensData = svc.Finance
		default:
			integration = svc.Integration.Tech
			installSnippet = svc.Installation.Tech.Local.Snippet
			lensData = svc.Tech
		}

		// Extract triples from intro problem + solution + steps
		introText := lensData.Problem + "\n" + lensData.Solution
		for _, step := range lensData.Steps {
			introText += "\n" + step.Desc
		}
		if strings.TrimSpace(introText) != "" {
			introTriples := ExtractTriples(introText, svc.Key)
			for i := range introTriples.Triples {
				introTriples.Triples[i].Evidence = "[intro:" + svc.Key + "] " + introTriples.Triples[i].Evidence
			}
			for _, t := range introTriples.Triples {
				key := metadataKey(t)
				if _, exists := metadata[key]; !exists {
					metadata[key] = &UseCaseMeta{
						Service:       svc.Key,
						Title:         lensData.Name + " (Intro)",
						Problem:       lensData.Problem,
						Solution:      lensData.Solution,
						CLISnippet:    installSnippet,
						APISnippet:    integration.API,
						WebhookEvents: integration.WebhookEvents,
					}
				}
			}
			merged.Triples = append(merged.Triples, introTriples.Triples...)
		}

		for _, uc := range usecases {
			// Run existing regex extractor on the use case text
			text := uc.Problem + "\n" + uc.Solution
			ts := ExtractTriples(text, svc.Key)

			// Tag each triple's Evidence with the use case title so
			// downstream assignSourceTriples can propagate it.
			for i := range ts.Triples {
				ts.Triples[i].Evidence = useCaseTag + uc.Title + "] " + ts.Triples[i].Evidence
			}

			// If regex extraction found nothing, create a synthetic triple
			// from the service key + use case title so it still appears in the tensor.
			if len(ts.Triples) == 0 {
				action := inferAction(uc.Solution)
				ts.Triples = append(ts.Triples, Triple{
					Service:    svc.Key,
					Action:     action,
					Output:     norm(uc.Title),
					Evidence:   useCaseTag + uc.Title + "] (synthetic)",
					Confidence: 0.60,
				})
			}

			// Build metadata sidecar keyed by "service|action|output"
			for _, t := range ts.Triples {
				key := metadataKey(t)
				if _, exists := metadata[key]; !exists {
					metadata[key] = &UseCaseMeta{
						Service:       svc.Key,
						Title:         uc.Title,
						Problem:       uc.Problem,
						Solution:      uc.Solution,
						CLISnippet:    installSnippet,
						APISnippet:    integration.API,
						WebhookEvents: integration.WebhookEvents,
					}
				}
			}

			merged.Triples = append(merged.Triples, ts.Triples...)
		}
	}

	merged.computeDimensions()
	return merged, metadata
}

// metadataKey builds a lookup key for a triple → UseCaseMeta mapping.
func metadataKey(t Triple) string {
	return t.Service + "|" + t.Action + "|" + t.Output
}

// MetadataKeyFromSource builds the same key from a SourceTriple.
func MetadataKeyFromSource(st SourceTriple) string {
	return st.Service + "|" + st.Action + "|" + st.Output
}

// inferAction picks a representative action word from solution text.
// Falls back to "implement" if no known verbs are found.
func inferAction(text string) string {
	lower := strings.ToLower(text)
	for _, verb := range []string{
		"scan", "detect", "analyze", "monitor", "trace", "compute",
		"score", "classify", "evaluate", "generate", "deliver",
		"build", "deploy", "integrate", "validate", "extract",
	} {
		if strings.Contains(lower, verb) {
			return verb
		}
	}
	return "implement"
}

// enrichedMetadataKey builds a collision-resistant lookup key that includes
// a hash of the use case title to prevent overwrite when multiple use cases
// share the same (service, action, output) triple.
func enrichedMetadataKey(t Triple, ucTitle string) string {
	// Simple 8-char hash from title to avoid collisions
	h := uint32(0)
	for _, c := range ucTitle {
		h = h*31 + uint32(c)
	}
	return fmt.Sprintf("%s|%s|%s|%08x", t.Service, t.Action, t.Output, h)
}

// MissionToTriplesStructured combines structured extraction (high confidence)
// with regex extraction, merging by (S,A,O) and keeping highest confidence.
// If cfg.Enabled is false, falls back to standard MissionToTriples.
func MissionToTriplesStructured(
	services []MissionService, lens string, cfg StructuredExtractionConfig,
) (*TripleSet, map[string]*UseCaseMeta) {
	if !cfg.Enabled {
		return MissionToTriples(services, lens)
	}

	// Run structured extraction first (high confidence)
	structTriples, structMeta := ExtractStructuredTriples(services, lens, cfg)

	// Run regex extraction (lower confidence)
	regexTriples, regexMeta := MissionToTriples(services, lens)

	// Merge triple sets (structured wins on duplicate keys)
	merged := MergeTripleSets(structTriples, regexTriples)

	// Merge metadata (structured wins)
	allMeta := make(map[string]*UseCaseMeta)
	for k, v := range regexMeta {
		allMeta[k] = v
	}
	for k, v := range structMeta {
		allMeta[k] = v
	}

	return merged, allMeta
}
