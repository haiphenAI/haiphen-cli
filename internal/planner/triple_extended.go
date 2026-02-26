package planner

import (
	"regexp"
	"strings"
)

// ---- Extended Regex Patterns for Triple Extraction ----
// These patterns capture sentence structures missed by the 7 primary patterns:
// passive voice, compound sentences, gerund phrases, relative clauses, enumerations.

// rePassive: "<subject> is/are/was/were/gets <past-participle> by/via/through <agent>"
// "data is enriched by the pipeline" → (data, enrich, pipeline)
var rePassive = regexp.MustCompile(
	`(?i)\b([a-zA-Z][a-zA-Z0-9_ ]{1,40}?)\s+` +
		`(?:is|are|was|were|gets?)\s+` +
		`(enriched|analyzed|processed|monitored|tracked|scanned|detected|validated|computed|scored|evaluated|classified|normalized|aggregated|collected|extracted|generated|delivered|stored|persisted|transformed|correlated|ingested|fetched|parsed|filtered|merged|deployed|reported|integrated|mapped|built|created|published|sent|loaded|cached|optimized|encrypted|decrypted|authenticated|authorized|verified|indexed|archived|streamed|consumed|produced|compiled|configured|registered|routed|scheduled|exported|imported|assessed|investigated|simulated|reconstructed)\s+` +
		`(?:by|via|through)\s+([a-zA-Z][a-zA-Z0-9_ ]{1,40})`)

// reCompound: "<verb1> <obj1> and/then/to <verb2> <obj2>"
// "analyze risk and generate reports" → 2 triples sharing implicit subject
var reCompound = regexp.MustCompile(
	`(?i)\b(analyze|compute|evaluate|process|transform|enrich|score|classify|aggregate|correlate|extract|fetch|ingest|monitor|detect|scan|validate|normalize|filter|merge|parse|assess|track|collect|build|generate|deliver|deploy|store|persist|report|map|integrate|load|create|produce)\s+` +
		`([a-zA-Z][a-zA-Z0-9_ ]{1,40}?)\s+` +
		`(?:and|then|to)\s+` +
		`(generate|produce|deliver|emit|output|build|create|send|publish|report|store|persist|deploy|write|compute|analyze|process|transform|enrich|score|evaluate|classify|aggregate|extract|validate|normalize|merge|filter|monitor|detect|track)\s+` +
		`([a-zA-Z][a-zA-Z0-9_ ]{1,40})`)

// reGerund: "<gerund> <object>" (standalone gerund phrase)
// "monitoring network traffic" → (_, monitor, network_traffic)
var reGerund = regexp.MustCompile(
	`(?i)\b(monitoring|scanning|tracking|analyzing|detecting|evaluating|processing|computing|scoring|classifying|aggregating|correlating|extracting|ingesting|fetching|validating|normalizing|filtering|merging|parsing|transforming|enriching|generating|delivering|deploying|storing|persisting|reporting|mapping|integrating|building|collecting|loading|producing|creating|publishing|assessing|investigating|simulating|reconstructing|streaming|indexing|archiving|optimizing|scheduling|routing|configuring)\s+` +
		`([a-zA-Z][a-zA-Z0-9_ ]{1,40})`)

// reRelativeClause: "<subject> that <verb> <object>"
// "system that monitors traffic" → (_, monitor, traffic)
var reRelativeClause = regexp.MustCompile(
	`(?i)\b([a-zA-Z][a-zA-Z0-9_ ]{1,40}?)\s+that\s+` +
		`(monitors|analyzes|detects|scans|generates|processes|computes|evaluates|scores|classifies|aggregates|correlates|extracts|ingests|fetches|validates|normalizes|filters|merges|parses|transforms|enriches|delivers|deploys|stores|persists|reports|maps|integrates|builds|collects|loads|produces|creates|publishes|tracks|assesses|investigates|simulates|reconstructs|manages|handles|routes|schedules|configures|streams|indexes|archives|optimizes)\s+` +
		`([a-zA-Z][a-zA-Z0-9_ ]{1,40})`)

// reEnumeration: "supports/provides/enables/includes <list of gerunds or nouns>"
// "supports scanning, monitoring, and alerting" → 3 triples with inferred verb
var reEnumeration = regexp.MustCompile(
	`(?i)\b(supports?|provides?|enables?|includes?|offers?|performs?)\s+` +
		`([a-zA-Z][a-zA-Z0-9_ ,]+(?:\s+and\s+[a-zA-Z][a-zA-Z0-9_ ]+))`)

// stemGerund converts a gerund to its base verb form.
// "monitoring" → "monitor", "analyzing" → "analyze", "scanning" → "scan"
func stemGerund(gerund string) string {
	g := strings.ToLower(gerund)

	// Explicit lookup for common/irregular gerunds
	gerundMap := map[string]string{
		"running": "run", "building": "build", "configuring": "configure",
		"scheduling": "schedule", "routing": "route", "archiving": "archive",
		"indexing": "index", "managing": "manage", "creating": "create",
		"producing": "produce", "publishing": "publish", "integrating": "integrate",
		"generating": "generate", "delivering": "deliver", "investigating": "investigate",
		"simulating": "simulate", "reconstructing": "reconstruct", "optimizing": "optimize",
		"monitoring": "monitor", "scanning": "scan", "tracking": "track",
		"analyzing": "analyze", "detecting": "detect", "evaluating": "evaluate",
		"processing": "process", "computing": "compute", "scoring": "score",
		"classifying": "classify", "aggregating": "aggregate", "correlating": "correlate",
		"extracting": "extract", "ingesting": "ingest", "fetching": "fetch",
		"validating": "validate", "normalizing": "normalize", "filtering": "filter",
		"merging": "merge", "parsing": "parse", "transforming": "transform",
		"enriching": "enrich", "deploying": "deploy", "storing": "store",
		"persisting": "persist", "reporting": "report", "mapping": "map",
		"collecting": "collect", "loading": "load", "assessing": "assess",
		"streaming": "stream", "alerting": "alert",
	}
	if base, ok := gerundMap[g]; ok {
		return base
	}

	// Fallback: strip -ing and apply heuristics
	if !strings.HasSuffix(g, "ing") || len(g) < 4 {
		return g
	}
	base := g[:len(g)-3] // strip "ing"

	// Double consonant: "scanning" → "scann" → "scan"
	if len(base) >= 2 && base[len(base)-1] == base[len(base)-2] {
		return base[:len(base)-1]
	}

	return base
}

// stemThirdPerson converts third-person singular verb to base form.
// "monitors" → "monitor", "analyzes" → "analyze", "detects" → "detect"
func stemThirdPerson(verb string) string {
	v := strings.ToLower(verb)
	if strings.HasSuffix(v, "sses") {
		return v[:len(v)-2] // "processes" → "process"
	}
	if strings.HasSuffix(v, "zes") {
		return v[:len(v)-1] // "analyzes" → "analyze"
	}
	if strings.HasSuffix(v, "ies") {
		return v[:len(v)-3] + "y" // "classifies" → "classify"
	}
	if strings.HasSuffix(v, "shes") || strings.HasSuffix(v, "ches") {
		return v[:len(v)-2] // "enriches" → "enrich"
	}
	if strings.HasSuffix(v, "es") {
		// "produces" → "produce", "generates" → "generate"
		base := v[:len(v)-1]
		if strings.HasSuffix(base, "e") {
			return base // already has trailing e
		}
		return v[:len(v)-2] // "indexes" → "index"
	}
	if strings.HasSuffix(v, "s") {
		return v[:len(v)-1] // "monitors" → "monitor"
	}
	return v
}

// stemPastParticiple converts past participle to base verb.
// "enriched" → "enrich", "analyzed" → "analyze", "processed" → "process"
func stemPastParticiple(pp string) string {
	p := strings.ToLower(pp)

	// Explicit lookup for common past participles
	ppMap := map[string]string{
		"enriched": "enrich", "analyzed": "analyze", "processed": "process",
		"monitored": "monitor", "tracked": "track", "scanned": "scan",
		"detected": "detect", "validated": "validate", "computed": "compute",
		"scored": "score", "evaluated": "evaluate", "classified": "classify",
		"normalized": "normalize", "aggregated": "aggregate", "collected": "collect",
		"extracted": "extract", "generated": "generate", "delivered": "deliver",
		"stored": "store", "persisted": "persist", "transformed": "transform",
		"correlated": "correlate", "ingested": "ingest", "fetched": "fetch",
		"parsed": "parse", "filtered": "filter", "merged": "merge",
		"deployed": "deploy", "reported": "report", "integrated": "integrate",
		"mapped": "map", "built": "build", "created": "create",
		"published": "publish", "sent": "send", "loaded": "load",
		"cached": "cache", "optimized": "optimize", "encrypted": "encrypt",
		"decrypted": "decrypt", "authenticated": "authenticate",
		"authorized": "authorize", "verified": "verify", "indexed": "index",
		"archived": "archive", "streamed": "stream", "consumed": "consume",
		"produced": "produce", "compiled": "compile", "configured": "configure",
		"registered": "register", "routed": "route", "scheduled": "schedule",
		"exported": "export", "imported": "import", "assessed": "assess",
		"investigated": "investigate", "simulated": "simulate",
		"reconstructed": "reconstruct",
	}
	if base, ok := ppMap[p]; ok {
		return base
	}

	// Fallback
	if strings.HasSuffix(p, "ed") {
		base := p[:len(p)-2]
		if len(base) == 0 {
			return p
		}
		// Double consonant: "scanned" → "scann" → "scan"
		if len(base) >= 2 && base[len(base)-1] == base[len(base)-2] {
			return base[:len(base)-1]
		}
		return base
	}
	if strings.HasSuffix(p, "d") {
		return p[:len(p)-1]
	}
	return p
}

// ExtractExtendedTriples applies the 5 extended patterns to a text block.
// Returns triples found by passive voice, compound, gerund, relative clause,
// and enumeration patterns. These supplement (not replace) the primary patterns.
func ExtractExtendedTriples(text string, serviceName string) []Triple {
	var triples []Triple
	seen := make(map[string]bool)

	lines := strings.Split(text, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		// Pattern E1: Passive voice
		// "data is enriched by the pipeline" → (pipeline, enrich, data)
		for _, m := range rePassive.FindAllStringSubmatch(line, -1) {
			subject := norm(m[1])
			verb := stemPastParticiple(m[2])
			agent := norm(m[3])
			t := Triple{
				Input:      subject,
				Action:     verb,
				Output:     agent, // agent is the actor, subject is the data
				Service:    serviceName,
				Evidence:   line,
				Confidence: 0.85,
			}
			addTriple(&triples, t, seen)
		}

		// Pattern E2: Compound sentence
		// "analyze risk and generate reports" → 2 triples
		for _, m := range reCompound.FindAllStringSubmatch(line, -1) {
			verb1 := norm(m[1])
			obj1 := norm(m[2])
			verb2 := norm(m[3])
			obj2 := norm(m[4])
			t1 := Triple{
				Input:      "",
				Action:     verb1,
				Output:     obj1,
				Service:    serviceName,
				Evidence:   line,
				Confidence: 0.85,
			}
			addTriple(&triples, t1, seen)
			t2 := Triple{
				Input:      obj1, // output of first becomes input of second
				Action:     verb2,
				Output:     obj2,
				Service:    serviceName,
				Evidence:   line,
				Confidence: 0.85,
			}
			addTriple(&triples, t2, seen)
		}

		// Pattern E3: Gerund phrase
		// "monitoring network traffic" → (_, monitor, network_traffic)
		for _, m := range reGerund.FindAllStringSubmatch(line, -1) {
			verb := stemGerund(m[1])
			obj := norm(m[2])
			t := Triple{
				Input:      "",
				Action:     verb,
				Output:     obj,
				Service:    serviceName,
				Evidence:   line,
				Confidence: 0.75,
			}
			addTriple(&triples, t, seen)
		}

		// Pattern E4: Relative clause
		// "system that monitors traffic" → (_, monitor, traffic)
		for _, m := range reRelativeClause.FindAllStringSubmatch(line, -1) {
			// m[1] = antecedent (ignored as data), m[2] = verb, m[3] = object
			verb := stemThirdPerson(m[2])
			obj := norm(m[3])
			t := Triple{
				Input:      "",
				Action:     verb,
				Output:     obj,
				Service:    serviceName,
				Evidence:   line,
				Confidence: 0.80,
			}
			addTriple(&triples, t, seen)
		}

		// Pattern E5: Enumeration
		// "supports scanning, monitoring, and alerting" → multiple triples
		for _, m := range reEnumeration.FindAllStringSubmatch(line, -1) {
			listText := m[2]
			// Split on commas and "and"
			items := splitEnumeration(listText)
			for _, item := range items {
				item = strings.TrimSpace(item)
				if item == "" {
					continue
				}
				verb := item
				obj := ""
				// If item contains a space, split into verb + object
				parts := strings.Fields(item)
				if len(parts) >= 2 {
					verb = parts[0]
					obj = strings.Join(parts[1:], "_")
				}
				// Stem if it's a gerund
				if strings.HasSuffix(strings.ToLower(verb), "ing") {
					verb = stemGerund(verb)
				}
				t := Triple{
					Input:      "",
					Action:     norm(verb),
					Output:     norm(obj),
					Service:    serviceName,
					Evidence:   line,
					Confidence: 0.70,
				}
				if t.Action != "" {
					addTriple(&triples, t, seen)
				}
			}
		}
	}

	return triples
}

// splitEnumeration splits "scanning, monitoring, and alerting" into items.
func splitEnumeration(text string) []string {
	// Remove trailing punctuation
	text = strings.TrimRight(text, ".,;:!?)")
	// Split on ", and " first, then "and", then ","
	text = strings.ReplaceAll(text, ", and ", ",")
	text = strings.ReplaceAll(text, " and ", ",")
	parts := strings.Split(text, ",")
	var result []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			result = append(result, p)
		}
	}
	return result
}

// MergeSelectiveStructured merges only novel structured triples into regex triples.
// A structured triple is "novel" if its (canonicalAction(verb), service) pair
// is not already present in the regex triple set. This prevents the homogenization
// that causes Tucker HOSVD collapse when all services get identical verb profiles.
func MergeSelectiveStructured(regex, structured *TripleSet) *TripleSet {
	if structured == nil || len(structured.Triples) == 0 {
		return regex
	}
	if regex == nil || len(regex.Triples) == 0 {
		return structured
	}

	// Build set of (canonicalAction(verb), service) pairs from regex triples
	type actionSvcPair struct {
		action  string
		service string
	}
	existing := make(map[actionSvcPair]bool)
	for _, t := range regex.Triples {
		canon := canonicalAction(t.Action)
		existing[actionSvcPair{action: canon, service: t.Service}] = true
	}

	// Filter structured triples: keep only those with novel (canon_verb, service) pairs
	merged := &TripleSet{
		Triples: make([]Triple, len(regex.Triples)),
	}
	copy(merged.Triples, regex.Triples)

	for _, t := range structured.Triples {
		canon := canonicalAction(t.Action)
		pair := actionSvcPair{action: canon, service: t.Service}
		if !existing[pair] {
			merged.Triples = append(merged.Triples, t)
			existing[pair] = true // don't add duplicates from structured either
		}
	}

	merged.computeDimensions()
	return merged
}
