package planner

import (
	"regexp"
	"sort"
	"strings"
)

// Triple represents an (Input, Action, Output) information flow unit.
type Triple struct {
	Input      string  `json:"input"`
	Action     string  `json:"action"`
	Output     string  `json:"output"`
	Service    string  `json:"service"`
	Evidence   string  `json:"evidence"`
	Confidence float64 `json:"confidence"`
}

// TripleSet holds extracted triples and derived unique dimensions.
type TripleSet struct {
	Triples  []Triple `json:"triples"`
	Services []string `json:"services"`
	Objects  []string `json:"objects"`
	Actions  []string `json:"actions"`
}

// ---- Regex patterns for software-domain triple extraction ----

// verbObjectFromSource: "<verb> <object> from <source>"
// For extraction verbs: source is Input (raw material), object is Output (product).
var reVerbObjFrom = regexp.MustCompile(
	`(?i)\b(ingest|fetch|read|load|import|pull|receive|consume|extract|collect|scrape|download|detect)\s+` +
		`([a-zA-Z][a-zA-Z0-9_ ]{1,40}?)\s+from\s+([a-zA-Z][a-zA-Z0-9_ ]{1,40})`)

// aggregateFromSource: "aggregate/gather/obtain <object> from <source>"
// For collection verbs: the object is what the service consumes (Input),
// and the source is the producing service (not a data object).
var reAggregateFrom = regexp.MustCompile(
	`(?i)\b(aggregate|gather|obtain|collect|receive)\s+` +
		`([a-zA-Z][a-zA-Z0-9_ ]{1,40}?)\s+from\s+([a-zA-Z][a-zA-Z0-9_ ]{1,40})`)

// processIntoOutput: "<process/analyze/transform> <input> into/to <output>"
var reProcessInto = regexp.MustCompile(
	`(?i)\b(process|analyze|compute|transform|convert|enrich|normalize|parse|map|score|classify|evaluate|aggregate|merge|correlate|decompose|generate|produce|deliver|build)\s+` +
		`([a-zA-Z][a-zA-Z0-9_ ]{1,40}?)\s+(?:into|to|→|->)\s+([a-zA-Z][a-zA-Z0-9_ ]{1,40})`)

// produceOutput: "<generate/produce/emit/output> <object>"
var reProduceOutput = regexp.MustCompile(
	`(?i)\b(generate|produce|emit|output|publish|send|deliver|write|store|persist|create|build|construct)\s+` +
		`([a-zA-Z][a-zA-Z0-9_ ]{1,40})`)

// storeInDest: "<store/save/persist> <object> in/to <destination>"
var reStoreIn = regexp.MustCompile(
	`(?i)\b(store|save|persist|write|insert|upsert|cache)\s+` +
		`([a-zA-Z][a-zA-Z0-9_ ]{1,40}?)\s+(?:in|to|into)\s+([a-zA-Z][a-zA-Z0-9_ ]{1,40})`)

// stepPattern: "step N: <action> the <object>" or numbered lists "1. <action> <object>"
var reStep = regexp.MustCompile(
	`(?i)(?:step\s*\d+[:.]\s*|^\s*\d+[.)]\s*)(` +
		`ingest|fetch|process|analyze|compute|transform|enrich|score|deliver|generate|evaluate|normalize|extract|classify` +
		`)\s+(?:the\s+)?([a-zA-Z][a-zA-Z0-9_ ]{1,40})`)

// colonList: "service: verb obj, verb obj, ..." (common in spec descriptions)
var reColonAction = regexp.MustCompile(
	`(?i)\b(ingest|fetch|process|analyze|compute|transform|enrich|score|deliver|generate|evaluate|normalize|extract|classify|aggregate|correlate|detect|monitor|track|validate|verify)\s+` +
		`([a-zA-Z][a-zA-Z0-9_ ]{1,40})`)

// ---- Extraction ----

// ExtractTriples extracts (Input, Action, Output) triples from text.
// serviceName labels all triples from this text block.
func ExtractTriples(text string, serviceName string) *TripleSet {
	var triples []Triple
	seen := make(map[string]bool) // dedup key: input|action|output

	lines := strings.Split(text, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		// Pattern 1a: aggregate/gather/collect object from source_service
		// "aggregate security report from secure engine"
		// → Input=security_report, Action=aggregate, Output="" (consumed, not produced)
		// The source ("secure engine" → "secure") is metadata, not a data object.
		matchedAggregate := false
		for _, m := range reAggregateFrom.FindAllStringSubmatch(line, -1) {
			t := Triple{
				Input:      norm(m[2]), // the object being collected
				Action:     norm(m[1]),
				Output:     "",          // this line is about consuming, not producing
				Service:    serviceName,
				Evidence:   line,
				Confidence: 0.90,
			}
			addTriple(&triples, t, seen)
			matchedAggregate = true
		}

		// Pattern 1b: verb object from source → (source, verb, object)
		// "extract entities from SEC filings" → source is raw material, object is product
		if !matchedAggregate {
			for _, m := range reVerbObjFrom.FindAllStringSubmatch(line, -1) {
				t := Triple{
					Input:      norm(m[3]),
					Action:     norm(m[1]),
					Output:     norm(m[2]),
					Service:    serviceName,
					Evidence:   line,
					Confidence: 0.90,
				}
				if addTriple(&triples, t, seen) {
					continue
				}
			}
		}

		// Pattern 2: process input into output → (input, process, output)
		for _, m := range reProcessInto.FindAllStringSubmatch(line, -1) {
			t := Triple{
				Input:      norm(m[2]),
				Action:     norm(m[1]),
				Output:     norm(m[3]),
				Service:    serviceName,
				Evidence:   line,
				Confidence: 0.90,
			}
			addTriple(&triples, t, seen)
		}

		// Pattern 3: store object in destination → (object, store, destination)
		for _, m := range reStoreIn.FindAllStringSubmatch(line, -1) {
			t := Triple{
				Input:      norm(m[2]),
				Action:     norm(m[1]),
				Output:     norm(m[3]),
				Service:    serviceName,
				Evidence:   line,
				Confidence: 0.85,
			}
			addTriple(&triples, t, seen)
		}

		// Pattern 4: step N: action object
		for _, m := range reStep.FindAllStringSubmatch(line, -1) {
			t := Triple{
				Input:      "", // filled by chaining later
				Action:     norm(m[1]),
				Output:     norm(m[2]),
				Service:    serviceName,
				Evidence:   line,
				Confidence: 0.80,
			}
			addTriple(&triples, t, seen)
		}
	}

	// Extended patterns: passive voice, compound, gerund, relative clause, enumeration.
	// These fire on the full text and add triples missed by the primary 7 patterns.
	extended := ExtractExtendedTriples(text, serviceName)
	for _, et := range extended {
		addTriple(&triples, et, seen)
	}

	// If high-confidence patterns yielded nothing, fall back to general action extraction
	if len(triples) == 0 {
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			for _, m := range reColonAction.FindAllStringSubmatch(line, -1) {
				t := Triple{
					Input:      "",
					Action:     norm(m[1]),
					Output:     norm(m[2]),
					Service:    serviceName,
					Evidence:   line,
					Confidence: 0.70,
				}
				addTriple(&triples, t, seen)
			}
		}
	}

	// Chain step-pattern triples: output of step N becomes input of step N+1
	chainSequentialTriples(triples)

	ts := &TripleSet{Triples: triples}
	ts.computeDimensions()
	return ts
}

// ExtractTriplesMultiService parses a multi-service text block.
// Each service section is delimited by "ServiceName:" on its own line.
func ExtractTriplesMultiService(text string) *TripleSet {
	sections := parseServiceSections(text)
	merged := &TripleSet{}

	for svc, body := range sections {
		ts := ExtractTriples(body, svc)
		merged.Triples = append(merged.Triples, ts.Triples...)
	}
	merged.computeDimensions()
	return merged
}

// ---- Helpers ----

func addTriple(triples *[]Triple, t Triple, seen map[string]bool) bool {
	key := strings.ToLower(t.Input + "|" + t.Action + "|" + t.Output)
	if seen[key] {
		return false
	}
	seen[key] = true
	*triples = append(*triples, t)
	return true
}

// serviceSuffixes are noise words that appear after a service name
// in phrases like "from secure engine" or "from risk service".
var serviceSuffixes = []string{"_engine", "_service", "_module", "_system", "_component", "_layer"}

func norm(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ToLower(s)
	// Strip trailing punctuation
	s = strings.TrimRight(s, ".,;:!?)")
	// Collapse whitespace
	result := strings.Join(strings.Fields(s), "_")
	// Strip service-name suffixes: "secure_engine" → "secure"
	for _, suf := range serviceSuffixes {
		if strings.HasSuffix(result, suf) {
			trimmed := strings.TrimSuffix(result, suf)
			if trimmed != "" {
				result = trimmed
			}
		}
	}
	return result
}

// chainSequentialTriples links step-pattern triples: output[i] → input[i+1]
func chainSequentialTriples(triples []Triple) {
	for i := 1; i < len(triples); i++ {
		if triples[i].Input == "" && triples[i-1].Output != "" &&
			triples[i].Service == triples[i-1].Service {
			triples[i].Input = triples[i-1].Output
		}
	}
}

func (ts *TripleSet) computeDimensions() {
	svcSet := make(map[string]bool)
	objSet := make(map[string]bool)
	actSet := make(map[string]bool)

	for _, t := range ts.Triples {
		if t.Service != "" {
			svcSet[t.Service] = true
		}
		if t.Input != "" {
			objSet[t.Input] = true
		}
		if t.Output != "" {
			objSet[t.Output] = true
		}
		if t.Action != "" {
			actSet[t.Action] = true
		}
	}

	ts.Services = sortedKeys(svcSet)
	ts.Objects = sortedKeys(objSet)
	ts.Actions = sortedKeys(actSet)
}

func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// parseServiceSections splits text by "ServiceName:" headers.
// Returns map[serviceName]bodyText.
func parseServiceSections(text string) map[string]string {
	sections := make(map[string]string)
	reHeader := regexp.MustCompile(`^([A-Za-z][A-Za-z0-9_-]*)\s*:\s*$`)

	lines := strings.Split(text, "\n")
	var currentSvc string
	var buf strings.Builder

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if m := reHeader.FindStringSubmatch(trimmed); m != nil {
			// Flush previous section
			if currentSvc != "" {
				sections[currentSvc] = buf.String()
			}
			currentSvc = norm(m[1])
			buf.Reset()
		} else if currentSvc != "" {
			buf.WriteString(line)
			buf.WriteByte('\n')
		} else {
			// Lines before any header go to "default" service
			if _, ok := sections["default"]; !ok && trimmed != "" {
				currentSvc = "default"
			}
			if currentSvc != "" {
				buf.WriteString(line)
				buf.WriteByte('\n')
			}
		}
	}
	if currentSvc != "" {
		sections[currentSvc] = buf.String()
	}
	return sections
}
