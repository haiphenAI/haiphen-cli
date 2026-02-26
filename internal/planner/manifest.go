package planner

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// ProblemManifest is a universal input format for the planning pipeline.
// It provides a structured way to describe a problem domain with services
// (domains), operations, entities, and cross-domain relationships.
type ProblemManifest struct {
	Name          string             `json:"name"`
	Description   string             `json:"description,omitempty"`
	Domains       []ManifestDomain   `json:"domains"`
	Relationships []ManifestRelation `json:"relationships,omitempty"`
	FreeText      string             `json:"free_text,omitempty"`
	Config        *PlanConfig        `json:"config,omitempty"`
}

// ManifestDomain maps to a service in the planning pipeline.
type ManifestDomain struct {
	Name        string              `json:"name"`
	Description string              `json:"description,omitempty"`
	Operations  []ManifestOperation `json:"operations"`
	Entities    []string            `json:"entities"`
}

// ManifestOperation describes one verb/action within a domain.
type ManifestOperation struct {
	Verb       string  `json:"verb"`
	Input      string  `json:"input,omitempty"`
	Output     string  `json:"output,omitempty"`
	Confidence float64 `json:"confidence,omitempty"`
	Evidence   string  `json:"evidence,omitempty"`
}

// ManifestRelation describes a cross-domain dependency.
type ManifestRelation struct {
	From string `json:"from"`
	To   string `json:"to"`
	Via  string `json:"via"`
}

// ParseManifestFile reads and parses a JSON manifest file.
func ParseManifestFile(path string) (*ProblemManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read manifest: %w", err)
	}
	var m ProblemManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse manifest JSON: %w", err)
	}
	return &m, nil
}

// ManifestToTriples converts a ProblemManifest to a TripleSet and
// optional UseCaseMeta map. Each domain becomes a service, operations
// map to action/object triples, and relationships become cross-domain triples.
func ManifestToTriples(m *ProblemManifest) (*TripleSet, map[string]*UseCaseMeta) {
	if m == nil || len(m.Domains) == 0 {
		return &TripleSet{}, nil
	}

	seen := make(map[string]bool) // "service|action|object" dedup
	var triples []Triple
	metadata := make(map[string]*UseCaseMeta)

	for _, domain := range m.Domains {
		svc := strings.ToLower(strings.TrimSpace(domain.Name))
		if svc == "" {
			continue
		}

		for _, op := range domain.Operations {
			verb := strings.ToLower(strings.TrimSpace(op.Verb))
			if verb == "" {
				continue
			}

			conf := op.Confidence
			if conf <= 0 {
				conf = 1.0
			}

			input := strings.ToLower(strings.TrimSpace(op.Input))
			output := strings.ToLower(strings.TrimSpace(op.Output))

			// If both input and output are provided, create a triple for each
			objects := []string{}
			if input != "" {
				objects = append(objects, input)
			}
			if output != "" && output != input {
				objects = append(objects, output)
			}
			// If neither input nor output, use domain entities as objects
			if len(objects) == 0 {
				for _, e := range domain.Entities {
					e = strings.ToLower(strings.TrimSpace(e))
					if e != "" {
						objects = append(objects, e)
					}
				}
			}
			// If still no objects, use the verb itself as the object
			if len(objects) == 0 {
				objects = []string{verb}
			}

			for _, obj := range objects {
				key := svc + "|" + verb + "|" + obj
				if seen[key] {
					continue
				}
				seen[key] = true

				t := Triple{
					Service:    svc,
					Action:     verb,
					Input:      obj,
					Output:     obj,
					Confidence: conf,
				}
				triples = append(triples, t)

				// Attach metadata if we have evidence
				if op.Evidence != "" {
					metaKey := fmt.Sprintf("%s:%s:%s", svc, verb, obj)
					metadata[metaKey] = &UseCaseMeta{
						Service: svc,
						Title:   fmt.Sprintf("%s %s", verb, obj),
						Problem: domain.Description,
					}
				}
			}
		}

		// Add entity triples — each entity appears as an object for the service
		for _, entity := range domain.Entities {
			entity = strings.ToLower(strings.TrimSpace(entity))
			if entity == "" {
				continue
			}
			// Only add if no operation already covers this entity
			key := svc + "|manage|" + entity
			if !seen[key] {
				seen[key] = true
				triples = append(triples, Triple{
					Service:    svc,
					Action:     "manage",
					Input:      entity,
					Output:     entity,
					Confidence: 0.5, // Lower confidence for implicit entity triples
				})
			}
		}
	}

	// Cross-domain relationships become triples linking two services
	for _, rel := range m.Relationships {
		from := strings.ToLower(strings.TrimSpace(rel.From))
		to := strings.ToLower(strings.TrimSpace(rel.To))
		via := strings.ToLower(strings.TrimSpace(rel.Via))
		if from == "" || to == "" || via == "" {
			continue
		}

		// Create triples in both directions through the shared entity
		keyFrom := from + "|produce|" + via
		if !seen[keyFrom] {
			seen[keyFrom] = true
			triples = append(triples, Triple{
				Service:    from,
				Action:     "produce",
				Input:      via,
				Output:     via,
				Confidence: 0.8,
			})
		}
		keyTo := to + "|consume|" + via
		if !seen[keyTo] {
			seen[keyTo] = true
			triples = append(triples, Triple{
				Service:    to,
				Action:     "consume",
				Input:      via,
				Output:     via,
				Confidence: 0.8,
			})
		}
	}

	// Merge with free-text triples if present
	if strings.TrimSpace(m.FreeText) != "" {
		freeTriples := ExtractTriplesMultiService(m.FreeText)
		for _, ft := range freeTriples.Triples {
			key := ft.Service + "|" + ft.Action + "|" + ft.Input
			if !seen[key] {
				seen[key] = true
				triples = append(triples, ft)
			}
		}
	}

	ts := &TripleSet{Triples: triples}
	ts.computeDimensions()

	if len(metadata) == 0 {
		return ts, nil
	}
	return ts, metadata
}

// manifestToSyntheticServices converts manifest domains to MissionService structs
// for corpus building (needed by TF-IDF enrichment).
func manifestToSyntheticServices(m *ProblemManifest) []MissionService {
	if m == nil {
		return nil
	}

	var services []MissionService
	for _, d := range m.Domains {
		key := strings.ToLower(strings.TrimSpace(d.Name))
		if key == "" {
			continue
		}

		// Build use case descriptions from operations
		var useCaseItems []string
		for _, op := range d.Operations {
			desc := op.Verb
			if op.Input != "" {
				desc += " " + op.Input
			}
			if op.Output != "" && op.Output != op.Input {
				desc += " → " + op.Output
			}
			useCaseItems = append(useCaseItems, desc)
		}

		svc := MissionService{
			Key:       key,
			ServiceID: key,
			Tech: MissionLens{
				Problem: d.Description,
			},
			UseCases: MissionUseCases{
				Tech: make([]MissionUseCase, 0),
			},
		}

		// Convert operations to use cases
		for _, op := range d.Operations {
			problem := fmt.Sprintf("Need to %s", op.Verb)
			if op.Input != "" {
				problem += " " + op.Input
			}
			solution := op.Verb
			if op.Output != "" {
				solution += " → " + op.Output
			}
			svc.UseCases.Tech = append(svc.UseCases.Tech, MissionUseCase{
				Title:    fmt.Sprintf("%s %s", strings.Title(op.Verb), op.Input),
				Problem:  problem,
				Solution: solution,
			})
		}

		services = append(services, svc)
	}

	return services
}

// RunManifestPipeline converts a ProblemManifest to triples and runs
// the full planning pipeline (discovery → enrichment → Tucker → coordinates → requirements).
func RunManifestPipeline(manifest *ProblemManifest) (*PlanResult, error) {
	if manifest == nil {
		return nil, fmt.Errorf("nil manifest")
	}

	triples, metadata := ManifestToTriples(manifest)
	if len(triples.Triples) == 0 {
		return nil, fmt.Errorf("manifest produced no triples")
	}

	// Build config: start from defaults, apply manifest overrides
	config := DefaultPlanConfig()
	if manifest.Name != "" {
		config.Name = manifest.Name
	}
	if manifest.Description != "" {
		config.Description = manifest.Description
	}
	if manifest.Config != nil {
		// Apply selective overrides from manifest config
		mc := manifest.Config
		if mc.NumSteps > 0 {
			config.NumSteps = mc.NumSteps
		}
		if mc.NumPhases > 0 {
			config.NumPhases = mc.NumPhases
		}
		if mc.T > 0 {
			config.T = mc.T
		}
		if mc.RankOverride != nil {
			config.RankOverride = mc.RankOverride
		}
	}

	// Build synthetic services for TF-IDF corpus
	services := manifestToSyntheticServices(manifest)

	// Route through the discovery pipeline (same as mission pipeline)
	if config.BasisDiscovery.Enabled {
		return runDiscoveryPipelineFromTriples(triples, services, "tech", config, metadata), nil
	}
	if config.Enrichment.Enabled {
		return runEnrichedPipelineFromTriples(triples, services, "tech", config, metadata), nil
	}
	return runPipelineFromTriples(triples, config, metadata), nil
}
