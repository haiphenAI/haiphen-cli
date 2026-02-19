package graph

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// DocType indicates the source document type for extraction tuning.
type DocType string

const (
	DocFiling10K  DocType = "filing_10k"
	DocFiling10Q  DocType = "filing_10q"
	DocFiling8K   DocType = "filing_8k"
	DocTranscript DocType = "transcript"
	DocNews       DocType = "news"
)

// EntityType categorizes an extracted entity.
type EntityType string

const (
	EntityCompany  EntityType = "company"
	EntityPerson   EntityType = "person"
	EntityMonetary EntityType = "monetary"
	EntityDate     EntityType = "date"
	EntityEvent    EntityType = "event"
)

// Mention records where an entity was found in the source text.
type Mention struct {
	Text     string `json:"text"`
	StartPos int    `json:"start_pos"`
	EndPos   int    `json:"end_pos"`
}

// Entity represents a single extracted named entity.
type Entity struct {
	Name       string     `json:"name"`
	Type       EntityType `json:"type"`
	Aliases    []string   `json:"aliases"`
	Mentions   []Mention  `json:"mentions"`
	Confidence float64    `json:"confidence"`
}

// EntitySet holds the result of entity extraction.
type EntitySet struct {
	Entities []Entity `json:"entities"`
}

// ------------------------------------------------
// Alias resolver
// ------------------------------------------------

// AliasResolver maintains a mapping of known entity aliases and corporate
// suffix normalization rules for deduplication.
type AliasResolver struct {
	// canonical maps a lowered alias to its canonical name.
	canonical map[string]string
}

// NewAliasResolver returns a resolver pre-loaded with common corporate aliases.
func NewAliasResolver() *AliasResolver {
	ar := &AliasResolver{
		canonical: make(map[string]string),
	}
	// Seed with well-known aliases (company name / ticker / informal).
	seeds := [][]string{
		{"Apple Inc.", "Apple", "AAPL"},
		{"Microsoft Corporation", "Microsoft", "MSFT"},
		{"Alphabet Inc.", "Alphabet", "Google", "GOOGL", "GOOG"},
		{"Amazon.com, Inc.", "Amazon.com Inc.", "Amazon", "AMZN"},
		{"Meta Platforms, Inc.", "Meta Platforms Inc.", "Meta", "Facebook", "META"},
		{"NVIDIA Corporation", "NVIDIA", "Nvidia", "NVDA"},
		{"Tesla, Inc.", "Tesla Inc.", "Tesla", "TSLA"},
		{"JPMorgan Chase & Co.", "JPMorgan Chase", "JPMorgan", "JPM"},
		{"Johnson & Johnson", "J&J", "JNJ"},
		{"Berkshire Hathaway Inc.", "Berkshire Hathaway", "BRK.A", "BRK.B"},
		{"UnitedHealth Group Incorporated", "UnitedHealth Group", "UnitedHealth", "UNH"},
		{"Exxon Mobil Corporation", "ExxonMobil", "Exxon Mobil", "Exxon", "XOM"},
		{"Visa Inc.", "Visa", "V"},
		{"Procter & Gamble Company", "Procter & Gamble", "P&G", "PG"},
		{"Walmart Inc.", "Walmart", "WMT"},
		{"Chevron Corporation", "Chevron", "CVX"},
		{"Mastercard Incorporated", "Mastercard", "MA"},
		{"Bank of America Corporation", "Bank of America", "BofA", "BAC"},
		{"Pfizer Inc.", "Pfizer", "PFE"},
		{"Broadcom Inc.", "Broadcom", "AVGO"},
		{"Oracle Corporation", "Oracle", "ORCL"},
		{"Cisco Systems, Inc.", "Cisco Systems Inc.", "Cisco", "CSCO"},
		{"Salesforce, Inc.", "Salesforce Inc.", "Salesforce", "CRM"},
		{"Intel Corporation", "Intel", "INTC"},
		{"International Business Machines Corporation", "IBM", "International Business Machines"},
		{"The Walt Disney Company", "Walt Disney", "Disney", "DIS"},
		{"Netflix, Inc.", "Netflix Inc.", "Netflix", "NFLX"},
		{"Adobe Inc.", "Adobe", "ADBE"},
		{"Goldman Sachs Group, Inc.", "Goldman Sachs Group Inc.", "Goldman Sachs", "GS"},
		{"Morgan Stanley", "MS"},
	}
	for _, group := range seeds {
		ar.AddGroup(group)
	}
	return ar
}

// AddGroup registers a set of aliases that all resolve to the first entry
// (the canonical name).
func (ar *AliasResolver) AddGroup(aliases []string) {
	if len(aliases) == 0 {
		return
	}
	canon := aliases[0]
	for _, a := range aliases {
		ar.canonical[strings.ToLower(strings.TrimSpace(a))] = canon
	}
}

// corporateSuffixes are stripped during normalization to find matches.
var corporateSuffixes = []string{
	", Inc.", " Inc.", ", Inc", " Inc",
	" Corporation", " Corp.", " Corp",
	", LLC", " LLC",
	", Ltd.", " Ltd.", ", Ltd", " Ltd",
	" & Co.", " & Co",
	" Company", " Co.",
	" Incorporated",
	", L.P.", " L.P.",
	" Group",
	" plc", " PLC",
	" S.A.", " SA",
	" N.V.",
	" SE",
}

// Resolve returns the canonical name for a given text, or the original text
// stripped of corporate suffixes if no alias is registered.
func (ar *AliasResolver) Resolve(text string) string {
	trimmed := strings.TrimSpace(text)
	lower := strings.ToLower(trimmed)

	// Direct lookup.
	if canon, ok := ar.canonical[lower]; ok {
		return canon
	}

	// Try stripping corporate suffixes and looking up again.
	stripped := trimmed
	for _, suf := range corporateSuffixes {
		if strings.HasSuffix(stripped, suf) {
			stripped = strings.TrimSuffix(stripped, suf)
			break
		}
	}
	strippedLower := strings.ToLower(strings.TrimSpace(stripped))
	if strippedLower != lower {
		if canon, ok := ar.canonical[strippedLower]; ok {
			return canon
		}
	}

	return trimmed
}

// IsKnown reports whether the resolver has any mapping for the text.
func (ar *AliasResolver) IsKnown(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	if _, ok := ar.canonical[lower]; ok {
		return true
	}
	stripped := text
	for _, suf := range corporateSuffixes {
		if strings.HasSuffix(stripped, suf) {
			stripped = strings.TrimSuffix(stripped, suf)
			break
		}
	}
	strippedLower := strings.ToLower(strings.TrimSpace(stripped))
	_, ok := ar.canonical[strippedLower]
	return ok
}

// ------------------------------------------------
// Compiled regex patterns
// ------------------------------------------------

// Company extraction patterns.
var (
	// reSuffix matches corporate suffixes. It captures the full suffix
	// including any trailing period. We use a positive lookahead equivalent
	// (the suffix must be followed by a non-alphanumeric char or end of string).
	reSuffix = regexp.MustCompile(
		`(?:,\s*)?(?:Inc\.|Inc|Incorporated|Corporation|Corp\.|Corp|LLC|Ltd\.|Ltd|Company|Co\.|& Co\.|L\.P\.|PLC|plc|S\.A\.|SA|N\.V\.|SE)(?:[^A-Za-z0-9]|$)`)

	// reTicker matches stock tickers like $AAPL or (NASDAQ: AAPL).
	reTicker = regexp.MustCompile(`(?:\$([A-Z]{1,5})|\((?:NASDAQ|NYSE|AMEX|OTC)\s*:\s*([A-Z]{1,5})\))`)
)

// Person extraction patterns.
var (
	// Title followed by name: "CEO John Smith" or "Chief Executive Officer Jane Doe".
	reTitleName = regexp.MustCompile(
		`(?i)\b((?:Chief\s+)?(?:Executive|Financial|Technology|Operating|Information|Marketing|Revenue|Strategy|Legal|Compliance|Risk|Data|Product|People|Human Resources)\s+Officer|` +
			`CEO|CFO|CTO|COO|CIO|CMO|CRO|CSO|CLO|CPO|CHRO|` +
			`President|Chairman|Chairwoman|Chairperson|Vice\s+Chairman|Vice\s+President|` +
			`Director|Managing\s+Director|Executive\s+Director|Senior\s+Director|` +
			`General\s+Counsel|Secretary|Treasurer|Controller|Comptroller|` +
			`Board\s+Member|Co-Founder|Founder|Partner|Senior\s+Partner|` +
			`Head\s+of\s+[A-Za-z ]{2,30})` +
			`(?:\s*,?\s+|\s+)` +
			`([A-Z][a-z]+(?:\s+[A-Z]\.?)?\s+[A-Z][a-z]+(?:\s+(?:Jr\.|Sr\.|III?|IV))?)\b`)

	// Name followed by title: "John Smith, CEO" or "Jane Doe, Chief Financial Officer".
	reNameTitle = regexp.MustCompile(
		`\b([A-Z][a-z]+(?:\s+[A-Z]\.?)?\s+[A-Z][a-z]+(?:\s+(?:Jr\.|Sr\.|III?|IV))?)` +
			`(?:\s*,\s*|\s+)` +
			`(?:the\s+)?` +
			`((?:Chief\s+)?(?:Executive|Financial|Technology|Operating|Information|Marketing|Revenue|Strategy|Legal|Compliance|Risk|Data|Product|People|Human Resources)\s+Officer|` +
			`CEO|CFO|CTO|COO|CIO|CMO|CRO|CSO|CLO|CPO|CHRO|` +
			`President|Chairman|Chairwoman|Chairperson|Vice\s+Chairman|Vice\s+President|` +
			`Director|Managing\s+Director|Executive\s+Director|Senior\s+Director|` +
			`General\s+Counsel|Secretary|Treasurer|Controller|Comptroller|` +
			`Board\s+Member|Co-Founder|Founder|Partner|Senior\s+Partner)\b`)

	// Mr./Ms./Dr./Mrs. patterns.
	reHonorific = regexp.MustCompile(
		`\b((?:Mr|Ms|Mrs|Dr|Prof)\.)\s+([A-Z][a-z]+(?:\s+[A-Z]\.?)?\s+[A-Z][a-z]+(?:\s+(?:Jr\.|Sr\.|III?|IV))?)\b`)
)

// Monetary extraction patterns.
var (
	// $1.5 billion, $500 million, $12,345, $12.50
	reMonetary = regexp.MustCompile(
		`\$\s*([\d,]+(?:\.\d+)?)\s*(billion|million|thousand|trillion|B|M|K|T|bn|mn|m|k)?\b`)

	// Revenue/income/profit context: "revenue of $X", "net income of $X", etc.
	reMonetaryContext = regexp.MustCompile(
		`(?i)(revenue|income|profit|loss|earnings|sales|margin|cash\s*flow|` +
			`assets|liabilities|equity|debt|capex|capital\s+expenditure|dividend|` +
			`EBITDA|EBIT|operating\s+(?:income|profit|loss)|net\s+(?:income|loss|profit|revenue)|` +
			`gross\s+(?:profit|margin|revenue)|total\s+(?:revenue|assets|liabilities))` +
			`[^$]{0,40}` +
			`\$\s*([\d,]+(?:\.\d+)?)\s*(billion|million|thousand|trillion|B|M|K|T|bn|mn|m|k)?`)
)

// Date extraction patterns.
var (
	// Standard date formats.
	reDateMDY = regexp.MustCompile(
		`\b((?:January|February|March|April|May|June|July|August|September|October|November|December)\s+\d{1,2},?\s+\d{4})\b`)
	reDateISO = regexp.MustCompile(`\b(\d{4}-\d{2}-\d{2})\b`)
	reDateSlash = regexp.MustCompile(`\b(\d{1,2}/\d{1,2}/\d{2,4})\b`)

	// Fiscal year/quarter patterns.
	reFiscal = regexp.MustCompile(
		`(?i)\b((?:fiscal\s+)?(?:year|FY)\s*\d{4}|` +
			`Q[1-4]\s*(?:\d{4}|FY\s*\d{4})|` +
			`(?:first|second|third|fourth)\s+quarter\s+(?:of\s+)?\d{4}|` +
			`(?:fiscal\s+)?(?:year|FY)\s+(?:ended|ending)\s+[A-Za-z]+\s+\d{1,2},?\s+\d{4})\b`)
)

// Event extraction patterns.
var (
	reEvent = regexp.MustCompile(
		`(?i)\b(acquired|acquisition\s+of|merged\s+with|merger\s+(?:with|of)|` +
			`restructured|restructuring|appointed|appointment\s+of|` +
			`resigned|resignation\s+of|filed\s+(?:for|a)|bankruptcy|` +
			`divested|divestiture|spin-?off|split|stock\s+split|` +
			`IPO|initial\s+public\s+offering|went\s+public|` +
			`settlement|lawsuit|litigation|patent\s+(?:infringement|filing)|` +
			`recall|data\s+breach|cybersecurity\s+incident|regulatory\s+(?:action|fine|penalty)|` +
			`layoff|workforce\s+reduction|downsizing|` +
			`joint\s+venture|partnership|strategic\s+(?:alliance|partnership)|` +
			`share\s+buyback|stock\s+repurchase)\b`)
)

// ------------------------------------------------
// Extractors
// ------------------------------------------------

// ExtractEntities runs the full NER pipeline on the given document.
func ExtractEntities(text string, docType DocType) *EntitySet {
	resolver := NewAliasResolver()
	var entities []Entity

	entities = append(entities, extractCompanies(text, resolver)...)
	entities = append(entities, extractPersons(text, docType)...)
	entities = append(entities, extractMonetary(text)...)
	entities = append(entities, extractDates(text)...)
	entities = append(entities, extractEvents(text)...)

	merged := dedup(entities, resolver)

	// Sort by first mention position for deterministic output.
	sort.Slice(merged, func(i, j int) bool {
		if len(merged[i].Mentions) == 0 {
			return true
		}
		if len(merged[j].Mentions) == 0 {
			return false
		}
		return merged[i].Mentions[0].StartPos < merged[j].Mentions[0].StartPos
	})

	return &EntitySet{Entities: merged}
}

// extractCompanies finds corporate entity names and stock tickers.
func extractCompanies(text string, resolver *AliasResolver) []Entity {
	var entities []Entity
	seen := make(map[string]int) // canonical name -> index in entities

	// Find corporate suffixes, then scan backwards for the company name.
	for _, match := range reSuffix.FindAllStringIndex(text, -1) {
		suffixStart := match[0]
		suffixEnd := match[1]

		// Scan backwards from the suffix to find the company name.
		// Company names consist of capitalized words, ampersands, dots,
		// hyphens, and apostrophes.
		nameStart := scanBackForCompanyName(text, suffixStart)
		if nameStart < 0 || nameStart >= suffixStart {
			continue
		}

		raw := text[nameStart:suffixEnd]
		// Must start with an uppercase letter.
		if len(raw) == 0 || !unicode.IsUpper(rune(raw[0])) {
			continue
		}

		// Trim any trailing period+whitespace that bled in.
		raw = strings.TrimRight(raw, " ")

		canon := resolver.Resolve(raw)
		confidence := 0.85
		if resolver.IsKnown(raw) {
			confidence = 0.95
		}

		mention := Mention{Text: raw, StartPos: nameStart, EndPos: nameStart + len(raw)}
		if idx, ok := seen[canon]; ok {
			entities[idx].Mentions = append(entities[idx].Mentions, mention)
			addAlias(&entities[idx], raw)
		} else {
			seen[canon] = len(entities)
			aliases := []string{raw}
			if canon != raw {
				aliases = append(aliases, canon)
			}
			entities = append(entities, Entity{
				Name:       canon,
				Type:       EntityCompany,
				Aliases:    aliases,
				Mentions:   []Mention{mention},
				Confidence: confidence,
			})
		}
	}

	// Ticker matches.
	for _, match := range reTicker.FindAllStringSubmatchIndex(text, -1) {
		var ticker string
		if match[2] >= 0 {
			ticker = text[match[2]:match[3]] // $AAPL style
		} else if match[4] >= 0 {
			ticker = text[match[4]:match[5]] // (NASDAQ: AAPL) style
		}
		if ticker == "" {
			continue
		}

		canon := resolver.Resolve(ticker)
		confidence := 0.90
		if resolver.IsKnown(ticker) {
			confidence = 0.95
		}

		mention := Mention{Text: text[match[0]:match[1]], StartPos: match[0], EndPos: match[1]}
		if idx, ok := seen[canon]; ok {
			entities[idx].Mentions = append(entities[idx].Mentions, mention)
			addAlias(&entities[idx], ticker)
		} else {
			seen[canon] = len(entities)
			aliases := []string{ticker}
			if canon != ticker {
				aliases = append(aliases, canon)
			}
			entities = append(entities, Entity{
				Name:       canon,
				Type:       EntityCompany,
				Aliases:    aliases,
				Mentions:   []Mention{mention},
				Confidence: confidence,
			})
		}
	}

	return entities
}

// extractPersons finds person names based on title/honorific context.
func extractPersons(text string, docType DocType) []Entity {
	var entities []Entity
	seen := make(map[string]int)

	addPerson := func(name string, start, end int, confidence float64) {
		name = strings.TrimSpace(name)
		if name == "" || len(name) < 3 {
			return
		}
		// Avoid matching common false positives.
		lower := strings.ToLower(name)
		if lower == "the company" || lower == "the board" || lower == "the committee" {
			return
		}

		key := strings.ToLower(name)
		mention := Mention{Text: name, StartPos: start, EndPos: end}
		if idx, ok := seen[key]; ok {
			entities[idx].Mentions = append(entities[idx].Mentions, mention)
		} else {
			seen[key] = len(entities)
			entities = append(entities, Entity{
				Name:       name,
				Type:       EntityPerson,
				Aliases:    []string{name},
				Mentions:   []Mention{mention},
				Confidence: confidence,
			})
		}
	}

	// Title followed by name: "CEO John Smith".
	for _, match := range reTitleName.FindAllStringSubmatchIndex(text, -1) {
		if match[4] >= 0 && match[5] >= 0 {
			name := text[match[4]:match[5]]
			conf := 0.85
			// Higher confidence for filings and transcripts.
			if docType == DocFiling10K || docType == DocFiling10Q || docType == DocFiling8K {
				conf = 0.90
			}
			addPerson(name, match[4], match[5], conf)
		}
	}

	// Name followed by title: "John Smith, CEO".
	for _, match := range reNameTitle.FindAllStringSubmatchIndex(text, -1) {
		if match[2] >= 0 && match[3] >= 0 {
			name := text[match[2]:match[3]]
			addPerson(name, match[2], match[3], 0.88)
		}
	}

	// Honorific patterns: "Mr. John Smith".
	for _, match := range reHonorific.FindAllStringSubmatchIndex(text, -1) {
		if match[4] >= 0 && match[5] >= 0 {
			name := text[match[4]:match[5]]
			addPerson(name, match[4], match[5], 0.80)
		}
	}

	return entities
}

// extractMonetary finds dollar amounts and associates them with financial context.
func extractMonetary(text string) []Entity {
	var entities []Entity

	// Context-aware monetary references (revenue of $X, net income of $X, etc).
	contextSeen := make(map[int]bool) // track start positions already captured via context

	for _, match := range reMonetaryContext.FindAllStringSubmatchIndex(text, -1) {
		contextLabel := ""
		if match[2] >= 0 && match[3] >= 0 {
			contextLabel = text[match[2]:match[3]]
		}
		amountStr := ""
		if match[4] >= 0 && match[5] >= 0 {
			amountStr = text[match[4]:match[5]]
		}
		unitStr := ""
		if match[6] >= 0 && match[7] >= 0 {
			unitStr = text[match[6]:match[7]]
		}

		amount := parseAmount(amountStr, unitStr)
		if amount == 0 {
			continue
		}

		fullText := text[match[0]:match[1]]
		name := formatMonetaryName(contextLabel, amount)

		entities = append(entities, Entity{
			Name:       name,
			Type:       EntityMonetary,
			Aliases:    []string{fullText},
			Mentions:   []Mention{{Text: fullText, StartPos: match[0], EndPos: match[1]}},
			Confidence: 0.90,
		})

		// Mark the dollar sign position to avoid double-counting.
		dollarIdx := strings.Index(fullText, "$")
		if dollarIdx >= 0 {
			contextSeen[match[0]+dollarIdx] = true
		}
	}

	// Standalone monetary values.
	for _, match := range reMonetary.FindAllStringSubmatchIndex(text, -1) {
		// Skip if already captured by context pattern.
		if contextSeen[match[0]] {
			continue
		}

		amountStr := ""
		if match[2] >= 0 && match[3] >= 0 {
			amountStr = text[match[2]:match[3]]
		}
		unitStr := ""
		if match[4] >= 0 && match[5] >= 0 {
			unitStr = text[match[4]:match[5]]
		}

		amount := parseAmount(amountStr, unitStr)
		if amount == 0 {
			continue
		}

		fullText := text[match[0]:match[1]]
		name := formatMonetaryValue(amount)

		entities = append(entities, Entity{
			Name:       name,
			Type:       EntityMonetary,
			Aliases:    []string{fullText},
			Mentions:   []Mention{{Text: fullText, StartPos: match[0], EndPos: match[1]}},
			Confidence: 0.75,
		})
	}

	return entities
}

// extractDates finds date references including fiscal periods.
func extractDates(text string) []Entity {
	var entities []Entity
	seen := make(map[string]int)

	addDate := func(raw string, start, end int, confidence float64) {
		key := strings.ToLower(strings.TrimSpace(raw))
		mention := Mention{Text: raw, StartPos: start, EndPos: end}
		if idx, ok := seen[key]; ok {
			entities[idx].Mentions = append(entities[idx].Mentions, mention)
		} else {
			seen[key] = len(entities)
			entities = append(entities, Entity{
				Name:       raw,
				Type:       EntityDate,
				Aliases:    []string{raw},
				Mentions:   []Mention{mention},
				Confidence: confidence,
			})
		}
	}

	for _, match := range reDateMDY.FindAllStringSubmatchIndex(text, -1) {
		addDate(text[match[2]:match[3]], match[2], match[3], 0.95)
	}
	for _, match := range reDateISO.FindAllStringSubmatchIndex(text, -1) {
		addDate(text[match[2]:match[3]], match[2], match[3], 0.95)
	}
	for _, match := range reDateSlash.FindAllStringSubmatchIndex(text, -1) {
		addDate(text[match[2]:match[3]], match[2], match[3], 0.80)
	}
	for _, match := range reFiscal.FindAllStringSubmatchIndex(text, -1) {
		addDate(text[match[2]:match[3]], match[2], match[3], 0.90)
	}

	return entities
}

// extractEvents finds corporate event keywords and their surrounding context.
func extractEvents(text string) []Entity {
	var entities []Entity

	for _, match := range reEvent.FindAllStringSubmatchIndex(text, -1) {
		keyword := text[match[2]:match[3]]

		// Capture some surrounding context for the mention (up to 80 chars each side).
		ctxStart := match[0] - 80
		if ctxStart < 0 {
			ctxStart = 0
		}
		ctxEnd := match[1] + 80
		if ctxEnd > len(text) {
			ctxEnd = len(text)
		}
		// Trim to word boundaries.
		for ctxStart > 0 && text[ctxStart] != ' ' {
			ctxStart++
		}
		for ctxEnd < len(text) && text[ctxEnd] != ' ' {
			ctxEnd++
		}
		context := strings.TrimSpace(text[ctxStart:ctxEnd])

		name := normalizeEventName(keyword)
		entities = append(entities, Entity{
			Name:       name,
			Type:       EntityEvent,
			Aliases:    []string{keyword},
			Mentions:   []Mention{{Text: context, StartPos: match[0], EndPos: match[1]}},
			Confidence: 0.80,
		})
	}

	return entities
}

// ------------------------------------------------
// Deduplication / merge
// ------------------------------------------------

// dedup merges entities with the same canonical name and type.
func dedup(entities []Entity, resolver *AliasResolver) []Entity {
	type key struct {
		name string
		typ  EntityType
	}
	idx := make(map[key]int)
	var merged []Entity

	for _, e := range entities {
		canonName := e.Name
		if e.Type == EntityCompany {
			canonName = resolver.Resolve(e.Name)
		}
		k := key{name: strings.ToLower(canonName), typ: e.Type}

		if mi, ok := idx[k]; ok {
			// Merge mentions.
			merged[mi].Mentions = append(merged[mi].Mentions, e.Mentions...)
			// Merge aliases.
			for _, a := range e.Aliases {
				addAlias(&merged[mi], a)
			}
			// Keep highest confidence.
			if e.Confidence > merged[mi].Confidence {
				merged[mi].Confidence = e.Confidence
			}
			// Prefer the canonical name from the resolver.
			if e.Type == EntityCompany {
				merged[mi].Name = canonName
			}
		} else {
			ne := Entity{
				Name:       canonName,
				Type:       e.Type,
				Aliases:    make([]string, len(e.Aliases)),
				Mentions:   make([]Mention, len(e.Mentions)),
				Confidence: e.Confidence,
			}
			copy(ne.Aliases, e.Aliases)
			copy(ne.Mentions, e.Mentions)
			idx[k] = len(merged)
			merged = append(merged, ne)
		}
	}

	return merged
}

// addAlias appends an alias to an entity if not already present.
func addAlias(e *Entity, alias string) {
	for _, a := range e.Aliases {
		if strings.EqualFold(a, alias) {
			return
		}
	}
	e.Aliases = append(e.Aliases, alias)
}

// ------------------------------------------------
// Helpers
// ------------------------------------------------

// scanBackForCompanyName scans backwards from suffixStart to find where the
// company name begins. Company names consist of sequences of capitalized words,
// ampersands, dots, hyphens, commas, and apostrophes. Returns the start index
// of the company name, or -1 if no valid name is found.
func scanBackForCompanyName(text string, suffixStart int) int {
	if suffixStart <= 0 {
		return -1
	}

	// Walk backward over spaces that precede the suffix.
	pos := suffixStart - 1
	for pos >= 0 && text[pos] == ' ' {
		pos--
	}
	if pos < 0 {
		return -1
	}

	// Now walk backward through valid company name characters.
	// We track word boundaries: each "word" should start with an uppercase letter
	// or be a connector (&, -, ').
	nameStart := pos + 1
	for pos >= 0 {
		ch := text[pos]

		// Connectors: &, -, ', comma, dot are valid inside company names.
		if ch == '&' || ch == '-' || ch == '\'' || ch == '.' {
			nameStart = pos
			pos--
			continue
		}

		// Comma followed by space is valid (e.g., "Amazon.com, Inc.").
		if ch == ',' {
			nameStart = pos
			pos--
			continue
		}

		// Space: look at the character before it to decide whether to continue.
		if ch == ' ' {
			if pos == 0 {
				break
			}
			// Check the character before the space. If it's a letter, dot, or
			// ampersand from a capitalized word, keep going.
			prev := text[pos-1]
			if isNameChar(prev) {
				pos--
				continue
			}
			break
		}

		// Letters and digits.
		if (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') {
			nameStart = pos
			pos--
			continue
		}

		// Anything else terminates the scan.
		break
	}

	// Verify the name starts with an uppercase letter.
	if nameStart >= len(text) || nameStart >= suffixStart {
		return -1
	}
	if text[nameStart] < 'A' || text[nameStart] > 'Z' {
		// Try advancing past leading connectors/spaces to find an uppercase start.
		for nameStart < suffixStart {
			if text[nameStart] >= 'A' && text[nameStart] <= 'Z' {
				break
			}
			nameStart++
		}
		if nameStart >= suffixStart {
			return -1
		}
	}

	return nameStart
}

// isNameChar returns true if the byte is a valid character within a company name word.
func isNameChar(ch byte) bool {
	return (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') ||
		(ch >= '0' && ch <= '9') || ch == '.' || ch == '&' || ch == '-' || ch == '\''
}

// parseAmount converts a captured amount string and optional unit to a float64.
func parseAmount(amountStr, unitStr string) float64 {
	if amountStr == "" {
		return 0
	}
	clean := strings.ReplaceAll(amountStr, ",", "")
	var val float64
	for _, c := range clean {
		if c == '.' {
			break
		}
		if c >= '0' && c <= '9' {
			val = val*10 + float64(c-'0')
		}
	}
	// Handle decimal part.
	parts := strings.SplitN(clean, ".", 2)
	if len(parts) == 2 {
		dec := parts[1]
		divisor := 1.0
		for _, c := range dec {
			if c >= '0' && c <= '9' {
				divisor *= 10
				val += float64(c-'0') / divisor
			}
		}
	}

	switch strings.ToLower(strings.TrimSpace(unitStr)) {
	case "trillion", "t":
		val *= 1e12
	case "billion", "b", "bn":
		val *= 1e9
	case "million", "m", "mn":
		val *= 1e6
	case "thousand", "k":
		val *= 1e3
	}

	return val
}

// formatMonetaryName creates a human-readable label for a monetary entity with context.
func formatMonetaryName(context string, amount float64) string {
	ctx := strings.TrimSpace(context)
	return ctx + ": " + formatMonetaryValue(amount)
}

// formatMonetaryValue formats a dollar amount in a human-readable way.
func formatMonetaryValue(amount float64) string {
	abs := math.Abs(amount)
	prefix := "$"
	if amount < 0 {
		prefix = "-$"
	}

	switch {
	case abs >= 1e12:
		return prefix + formatFloat(abs/1e12) + " trillion"
	case abs >= 1e9:
		return prefix + formatFloat(abs/1e9) + " billion"
	case abs >= 1e6:
		return prefix + formatFloat(abs/1e6) + " million"
	case abs >= 1e4:
		return prefix + formatFloat(abs/1e3) + " thousand"
	default:
		return prefix + formatFloat(abs)
	}
}

// formatFloat formats a float with up to 2 decimal places, trimming trailing zeros.
func formatFloat(v float64) string {
	s := strings.TrimRight(strings.TrimRight(
		strings.Replace(
			floatToString(v, 2), ",", "", -1),
		"0"), ".")
	if s == "" {
		return "0"
	}
	return s
}

// floatToString converts a float to a string with the given number of decimal places.
// Zero-dependency implementation (no fmt.Sprintf for floating-point).
func floatToString(v float64, decimals int) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "0"
	}

	neg := v < 0
	v = math.Abs(v)

	// Round to the given number of decimal places.
	mult := math.Pow(10, float64(decimals))
	rounded := math.Round(v * mult)

	intPart := int64(rounded / mult)
	fracPart := int64(rounded) - intPart*int64(mult)

	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}

	// Integer part.
	iStr := intToString(intPart)
	b.WriteString(iStr)

	// Decimal part.
	if decimals > 0 {
		b.WriteByte('.')
		fStr := intToString(fracPart)
		// Pad with leading zeros.
		for i := len(fStr); i < decimals; i++ {
			b.WriteByte('0')
		}
		b.WriteString(fStr)
	}

	return b.String()
}

// intToString converts a non-negative int64 to its string representation.
func intToString(n int64) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append(digits, byte('0'+n%10))
		n /= 10
	}
	// Reverse.
	for i, j := 0, len(digits)-1; i < j; i, j = i+1, j-1 {
		digits[i], digits[j] = digits[j], digits[i]
	}
	return string(digits)
}

// normalizeEventName converts a keyword match into a canonical event name.
func normalizeEventName(keyword string) string {
	lower := strings.ToLower(strings.TrimSpace(keyword))
	switch {
	case strings.Contains(lower, "acqui"):
		return "Acquisition"
	case strings.Contains(lower, "merg"):
		return "Merger"
	case strings.Contains(lower, "restructur"):
		return "Restructuring"
	case strings.Contains(lower, "appoint"):
		return "Appointment"
	case strings.Contains(lower, "resign"):
		return "Resignation"
	case strings.Contains(lower, "bankrupt"):
		return "Bankruptcy"
	case strings.Contains(lower, "divest") || strings.Contains(lower, "spin"):
		return "Divestiture"
	case strings.Contains(lower, "split"):
		return "Stock Split"
	case strings.Contains(lower, "ipo") || strings.Contains(lower, "initial public") || strings.Contains(lower, "went public"):
		return "IPO"
	case strings.Contains(lower, "settlement"):
		return "Settlement"
	case strings.Contains(lower, "lawsuit") || strings.Contains(lower, "litigation"):
		return "Litigation"
	case strings.Contains(lower, "patent"):
		return "Patent"
	case strings.Contains(lower, "recall"):
		return "Product Recall"
	case strings.Contains(lower, "breach") || strings.Contains(lower, "cybersecurity"):
		return "Cybersecurity Incident"
	case strings.Contains(lower, "regulatory") || strings.Contains(lower, "fine") || strings.Contains(lower, "penalty"):
		return "Regulatory Action"
	case strings.Contains(lower, "layoff") || strings.Contains(lower, "reduction") || strings.Contains(lower, "downsizing"):
		return "Workforce Reduction"
	case strings.Contains(lower, "joint venture"):
		return "Joint Venture"
	case strings.Contains(lower, "partnership") || strings.Contains(lower, "alliance"):
		return "Strategic Partnership"
	case strings.Contains(lower, "buyback") || strings.Contains(lower, "repurchase"):
		return "Share Buyback"
	case strings.Contains(lower, "filed"):
		return "Filing"
	default:
		return strings.Title(lower)
	}
}
