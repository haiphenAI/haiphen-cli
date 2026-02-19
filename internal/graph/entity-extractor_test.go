package graph

import (
	"strings"
	"testing"
)

// ------------------------------------------------
// Company extraction
// ------------------------------------------------

func TestExtractCompaniesFromCorpSuffix(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		wantName string
		wantType EntityType
	}{
		{
			name:     "Inc suffix",
			text:     "Apple Inc. reported strong earnings this quarter.",
			wantName: "Apple Inc.",
			wantType: EntityCompany,
		},
		{
			name:     "Corporation suffix",
			text:     "Microsoft Corporation filed its annual report.",
			wantName: "Microsoft Corporation",
			wantType: EntityCompany,
		},
		{
			name:     "LLC suffix",
			text:     "Acme Holdings LLC was formed in Delaware.",
			wantName: "Acme Holdings LLC",
			wantType: EntityCompany,
		},
		{
			name:     "Ltd suffix",
			text:     "Barclays Ltd. disclosed new positions.",
			wantName: "Barclays Ltd.",
			wantType: EntityCompany,
		},
		{
			name:     "Corp suffix",
			text:     "Intel Corp. announced a restructuring plan.",
			wantName: "Intel Corp.",
			wantType: EntityCompany,
		},
		{
			name:     "Co. suffix",
			text:     "JPMorgan Chase & Co. reported record revenue.",
			wantName: "JPMorgan Chase & Co.",
			wantType: EntityCompany,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			es := ExtractEntities(tt.text, DocFiling10K)
			found := false
			for _, e := range es.Entities {
				if e.Type == tt.wantType {
					// Check if canonical name or any alias matches.
					if e.Name == tt.wantName || containsAlias(e.Aliases, tt.wantName) {
						found = true
						break
					}
					// Also accept resolved canonical names.
					resolver := NewAliasResolver()
					canon := resolver.Resolve(tt.wantName)
					if e.Name == canon {
						found = true
						break
					}
				}
			}
			if !found {
				names := entityNames(es, tt.wantType)
				t.Errorf("expected company %q, got entities: %v", tt.wantName, names)
			}
		})
	}
}

func TestExtractTicker(t *testing.T) {
	tests := []struct {
		name       string
		text       string
		wantCanon  string
		wantTicker string
	}{
		{
			name:       "dollar-sign ticker",
			text:       "Shares of $AAPL rose 3% in after-hours trading.",
			wantCanon:  "Apple Inc.",
			wantTicker: "AAPL",
		},
		{
			name:       "exchange-prefixed ticker",
			text:       "Trading under (NASDAQ: MSFT), the stock hit new highs.",
			wantCanon:  "Microsoft Corporation",
			wantTicker: "MSFT",
		},
		{
			name:       "NYSE ticker",
			text:       "The company trades on (NYSE: JPM) and released earnings.",
			wantCanon:  "JPMorgan Chase & Co.",
			wantTicker: "JPM",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			es := ExtractEntities(tt.text, DocNews)
			found := false
			for _, e := range es.Entities {
				if e.Type == EntityCompany {
					if e.Name == tt.wantCanon || containsAlias(e.Aliases, tt.wantTicker) {
						found = true
						break
					}
				}
			}
			if !found {
				names := entityNames(es, EntityCompany)
				t.Errorf("expected company with ticker %q (canonical %q), got: %v",
					tt.wantTicker, tt.wantCanon, names)
			}
		})
	}
}

func TestExtractCompaniesFrom10KText(t *testing.T) {
	text := `ITEM 1. BUSINESS

Apple Inc. ("Apple" or the "Company") designs, manufactures, and markets
smartphones, personal computers, tablets, wearables and accessories, and sells
a variety of related services. The Company's fiscal year is the 52- or
53-week period that ends on the last Saturday of September.

The Company competes with Samsung Electronics Co., Ltd., Alphabet Inc.
(parent of Google LLC), and Microsoft Corporation in various product
categories. Apple's wholly-owned subsidiary, Beats Electronics LLC,
manufactures audio products.

$AAPL closed at $185.92 on the last trading day of the fiscal year.`

	es := ExtractEntities(text, DocFiling10K)

	// Should find Apple Inc. as the primary entity.
	appleFound := false
	for _, e := range es.Entities {
		if e.Type == EntityCompany && e.Name == "Apple Inc." {
			appleFound = true
			// The ticker $AAPL should be merged as an alias or separate entity
			// referencing the same canonical name.
			if len(e.Mentions) < 2 {
				t.Errorf("Apple Inc. should have multiple mentions (corp name + ticker), got %d", len(e.Mentions))
			}
			break
		}
	}
	if !appleFound {
		names := entityNames(es, EntityCompany)
		t.Errorf("expected Apple Inc. in 10-K text, got companies: %v", names)
	}

	// Should find at least these companies.
	wantCompanies := []string{"Microsoft Corporation", "Alphabet Inc."}
	for _, want := range wantCompanies {
		resolver := NewAliasResolver()
		canon := resolver.Resolve(want)
		found := false
		for _, e := range es.Entities {
			if e.Type == EntityCompany && (e.Name == want || e.Name == canon || containsAlias(e.Aliases, want)) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected company %q in 10-K text", want)
		}
	}
}

// ------------------------------------------------
// Person extraction
// ------------------------------------------------

func TestExtractPersonsWithTitles(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		wantName string
	}{
		{
			name:     "CEO before name",
			text:     "CEO Tim Cook announced the new product line.",
			wantName: "Tim Cook",
		},
		{
			name:     "name comma title",
			text:     "Tim Cook, Chief Executive Officer, presented the keynote.",
			wantName: "Tim Cook",
		},
		{
			name:     "CFO before name",
			text:     "CFO Luca Maestri discussed the financial outlook.",
			wantName: "Luca Maestri",
		},
		{
			name:     "Chairman title",
			text:     "Chairman Arthur Levinson opened the meeting.",
			wantName: "Arthur Levinson",
		},
		{
			name:     "Director title",
			text:     "Director Andrea Jung joined the board in 2008.",
			wantName: "Andrea Jung",
		},
		{
			name:     "name comma President",
			text:     "Satya Nadella, President, delivered the annual address.",
			wantName: "Satya Nadella",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			es := ExtractEntities(tt.text, DocFiling10K)
			found := false
			for _, e := range es.Entities {
				if e.Type == EntityPerson && e.Name == tt.wantName {
					found = true
					break
				}
			}
			if !found {
				names := entityNames(es, EntityPerson)
				t.Errorf("expected person %q, got: %v", tt.wantName, names)
			}
		})
	}
}

func TestExtractPersonsHonorific(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		wantName string
	}{
		{
			name:     "Mr. prefix",
			text:     "Mr. Warren Buffett commented on the acquisition.",
			wantName: "Warren Buffett",
		},
		{
			name:     "Dr. prefix",
			text:     "Dr. Lisa Su presented the chip roadmap.",
			wantName: "Lisa Su",
		},
		{
			name:     "Ms. prefix",
			text:     "Ms. Mary Barra discussed EV strategy.",
			wantName: "Mary Barra",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			es := ExtractEntities(tt.text, DocNews)
			found := false
			for _, e := range es.Entities {
				if e.Type == EntityPerson && e.Name == tt.wantName {
					found = true
					break
				}
			}
			if !found {
				names := entityNames(es, EntityPerson)
				t.Errorf("expected person %q, got: %v", tt.wantName, names)
			}
		})
	}
}

func TestExtractPersonsFromBoardSection(t *testing.T) {
	text := `DIRECTORS AND EXECUTIVE OFFICERS

The following table sets forth the directors and executive officers of the Company:

CEO Tim Cook leads the executive team. CFO Luca Maestri oversees financial planning.
Senior Vice President Craig Federighi manages software engineering.
General Counsel Katherine Adams handles all legal matters.
Mr. James Bell serves as an independent director.`

	es := ExtractEntities(text, DocFiling10K)

	wantPersons := []string{"Tim Cook", "Luca Maestri", "Katherine Adams", "James Bell"}
	for _, want := range wantPersons {
		found := false
		for _, e := range es.Entities {
			if e.Type == EntityPerson && e.Name == want {
				found = true
				break
			}
		}
		if !found {
			names := entityNames(es, EntityPerson)
			t.Errorf("expected person %q in board section, got: %v", want, names)
		}
	}
}

// ------------------------------------------------
// Alias resolution
// ------------------------------------------------

func TestAliasResolution(t *testing.T) {
	resolver := NewAliasResolver()

	tests := []struct {
		input string
		want  string
	}{
		{"Apple Inc.", "Apple Inc."},
		{"Apple", "Apple Inc."},
		{"AAPL", "Apple Inc."},
		{"Microsoft Corporation", "Microsoft Corporation"},
		{"Microsoft", "Microsoft Corporation"},
		{"MSFT", "Microsoft Corporation"},
		{"Google", "Alphabet Inc."},
		{"GOOGL", "Alphabet Inc."},
		{"Facebook", "Meta Platforms, Inc."},
		{"META", "Meta Platforms, Inc."},
		{"JPMorgan", "JPMorgan Chase & Co."},
		{"JPM", "JPMorgan Chase & Co."},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := resolver.Resolve(tt.input)
			if got != tt.want {
				t.Errorf("Resolve(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestAliasResolutionSuffixStripping(t *testing.T) {
	resolver := NewAliasResolver()

	// "Apple Corporation" should resolve to "Apple Inc." because stripping
	// "Corporation" yields "Apple" which is a known alias.
	got := resolver.Resolve("Apple Corporation")
	if got != "Apple Inc." {
		t.Errorf("Resolve('Apple Corporation') = %q, want 'Apple Inc.'", got)
	}
}

func TestAliasResolutionUnknown(t *testing.T) {
	resolver := NewAliasResolver()

	// Unknown company should be returned as-is.
	got := resolver.Resolve("Acme Widgets Inc.")
	if got != "Acme Widgets Inc." {
		t.Errorf("Resolve('Acme Widgets Inc.') = %q, want 'Acme Widgets Inc.'", got)
	}
}

func TestAliasResolverAddGroup(t *testing.T) {
	resolver := NewAliasResolver()
	resolver.AddGroup([]string{"Acme Corp.", "Acme", "ACM"})

	if got := resolver.Resolve("ACM"); got != "Acme Corp." {
		t.Errorf("Resolve('ACM') = %q, want 'Acme Corp.'", got)
	}
	if got := resolver.Resolve("Acme"); got != "Acme Corp." {
		t.Errorf("Resolve('Acme') = %q, want 'Acme Corp.'", got)
	}
}

func TestAliasResolverIsKnown(t *testing.T) {
	resolver := NewAliasResolver()
	if !resolver.IsKnown("Apple") {
		t.Error("IsKnown('Apple') should be true")
	}
	if !resolver.IsKnown("AAPL") {
		t.Error("IsKnown('AAPL') should be true")
	}
	if resolver.IsKnown("UnknownCompanyXYZ") {
		t.Error("IsKnown('UnknownCompanyXYZ') should be false")
	}
}

// ------------------------------------------------
// Monetary extraction
// ------------------------------------------------

func TestExtractMonetaryValues(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		wantType EntityType
		wantAny  bool // at least one monetary entity extracted
	}{
		{
			name:     "billion dollar amount",
			text:     "Total revenue was $394.3 billion for fiscal year 2023.",
			wantType: EntityMonetary,
			wantAny:  true,
		},
		{
			name:     "million dollar amount",
			text:     "Net income reached $97.0 million in Q4.",
			wantType: EntityMonetary,
			wantAny:  true,
		},
		{
			name:     "plain dollar amount",
			text:     "The stock closed at $185.92.",
			wantType: EntityMonetary,
			wantAny:  true,
		},
		{
			name:     "thousand dollar amount",
			text:     "Operating expenses were $50 thousand for the period.",
			wantType: EntityMonetary,
			wantAny:  true,
		},
		{
			name:     "no monetary value",
			text:     "The company expanded operations in Europe.",
			wantType: EntityMonetary,
			wantAny:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			es := ExtractEntities(tt.text, DocFiling10K)
			found := false
			for _, e := range es.Entities {
				if e.Type == tt.wantType {
					found = true
					break
				}
			}
			if found != tt.wantAny {
				t.Errorf("monetary entity found=%v, want=%v; entities=%v",
					found, tt.wantAny, entityNames(es, tt.wantType))
			}
		})
	}
}

func TestExtractMonetaryWithContext(t *testing.T) {
	text := "Total revenue of $394.3 billion and net income of $97.0 billion were reported."
	es := ExtractEntities(text, DocFiling10K)

	monetaryCount := 0
	for _, e := range es.Entities {
		if e.Type == EntityMonetary {
			monetaryCount++
		}
	}
	if monetaryCount < 2 {
		t.Errorf("expected at least 2 monetary entities (revenue + net income), got %d", monetaryCount)
	}
}

func TestParseAmount(t *testing.T) {
	tests := []struct {
		amount string
		unit   string
		want   float64
	}{
		{"394.3", "billion", 394.3e9},
		{"97", "million", 97e6},
		{"50", "thousand", 50e3},
		{"1,234", "", 1234},
		{"12.50", "", 12.50},
		{"2.5", "B", 2.5e9},
		{"500", "M", 500e6},
		{"10", "K", 10e3},
		{"1.2", "trillion", 1.2e12},
		{"", "", 0},
	}

	for _, tt := range tests {
		t.Run(tt.amount+"_"+tt.unit, func(t *testing.T) {
			got := parseAmount(tt.amount, tt.unit)
			if !floatClose(got, tt.want, 1) {
				t.Errorf("parseAmount(%q, %q) = %g, want %g", tt.amount, tt.unit, got, tt.want)
			}
		})
	}
}

// ------------------------------------------------
// Date extraction
// ------------------------------------------------

func TestExtractDates(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		wantDate string
	}{
		{
			name:     "month day year",
			text:     "The filing was submitted on September 30, 2023.",
			wantDate: "September 30, 2023",
		},
		{
			name:     "ISO date",
			text:     "As of 2023-12-31 the company held positions.",
			wantDate: "2023-12-31",
		},
		{
			name:     "fiscal year",
			text:     "Results for fiscal year 2023 were strong.",
			wantDate: "fiscal year 2023",
		},
		{
			name:     "quarter",
			text:     "Q4 2023 earnings exceeded expectations.",
			wantDate: "Q4 2023",
		},
		{
			name:     "fiscal year ended",
			text:     "For the fiscal year ended September 30, 2023 the company reported gains.",
			wantDate: "fiscal year ended September 30, 2023",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			es := ExtractEntities(tt.text, DocFiling10K)
			found := false
			for _, e := range es.Entities {
				if e.Type == EntityDate {
					if strings.EqualFold(e.Name, tt.wantDate) {
						found = true
						break
					}
				}
			}
			if !found {
				names := entityNames(es, EntityDate)
				t.Errorf("expected date %q, got: %v", tt.wantDate, names)
			}
		})
	}
}

// ------------------------------------------------
// Event extraction
// ------------------------------------------------

func TestExtractEvents(t *testing.T) {
	tests := []struct {
		name      string
		text      string
		wantEvent string
	}{
		{
			name:      "acquisition",
			text:      "The company acquired a smaller competitor for $2.1 billion.",
			wantEvent: "Acquisition",
		},
		{
			name:      "merger",
			text:      "The board approved a merger with XYZ Corp.",
			wantEvent: "Merger",
		},
		{
			name:      "restructuring",
			text:      "The firm announced a major restructuring of its operations.",
			wantEvent: "Restructuring",
		},
		{
			name:      "appointment",
			text:      "The board appointed a new chief financial officer.",
			wantEvent: "Appointment",
		},
		{
			name:      "resignation",
			text:      "The CEO resigned effective immediately.",
			wantEvent: "Resignation",
		},
		{
			name:      "bankruptcy",
			text:      "The company filed for bankruptcy protection.",
			wantEvent: "Bankruptcy",
		},
		{
			name:      "layoff",
			text:      "A workforce reduction affecting 10,000 employees was announced.",
			wantEvent: "Workforce Reduction",
		},
		{
			name:      "data breach",
			text:      "The company disclosed a data breach affecting customer records.",
			wantEvent: "Cybersecurity Incident",
		},
		{
			name:      "stock split",
			text:      "The board approved a 4-for-1 stock split.",
			wantEvent: "Stock Split",
		},
		{
			name:      "share buyback",
			text:      "The company authorized a $90 billion share buyback program.",
			wantEvent: "Share Buyback",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			es := ExtractEntities(tt.text, DocNews)
			found := false
			for _, e := range es.Entities {
				if e.Type == EntityEvent && e.Name == tt.wantEvent {
					found = true
					break
				}
			}
			if !found {
				names := entityNames(es, EntityEvent)
				t.Errorf("expected event %q, got: %v", tt.wantEvent, names)
			}
		})
	}
}

// ------------------------------------------------
// Dedup / merge
// ------------------------------------------------

func TestDedupMergesSameEntity(t *testing.T) {
	text := `Apple Inc. reported strong results. Apple announced new products.
$AAPL shares rose 3%. Apple Inc. expanded its services segment.`

	es := ExtractEntities(text, DocFiling10K)

	appleCount := 0
	for _, e := range es.Entities {
		if e.Type == EntityCompany && e.Name == "Apple Inc." {
			appleCount++
			// Should have merged mentions from "Apple Inc." (x2) and "$AAPL" (x1).
			if len(e.Mentions) < 3 {
				t.Errorf("Apple Inc. expected >= 3 merged mentions, got %d", len(e.Mentions))
			}
			// Should have aliases for both the full name and ticker.
			hasInc := containsAlias(e.Aliases, "Apple Inc.")
			hasTicker := containsAlias(e.Aliases, "AAPL")
			if !hasInc {
				t.Error("missing alias 'Apple Inc.'")
			}
			if !hasTicker {
				t.Error("missing alias 'AAPL'")
			}
		}
	}
	if appleCount != 1 {
		t.Errorf("expected exactly 1 Apple company entity after dedup, got %d", appleCount)
	}
}

func TestDedupKeepsHighestConfidence(t *testing.T) {
	text := `Microsoft Corporation was mentioned. $MSFT also appeared.`

	es := ExtractEntities(text, DocNews)

	for _, e := range es.Entities {
		if e.Type == EntityCompany && e.Name == "Microsoft Corporation" {
			if e.Confidence < 0.90 {
				t.Errorf("expected confidence >= 0.90 for known company, got %f", e.Confidence)
			}
			return
		}
	}
	t.Error("expected Microsoft Corporation entity after dedup")
}

func TestDedupDoesNotMergeDifferentTypes(t *testing.T) {
	// "Apple Inc." as company and a hypothetical date should remain separate.
	text := `Apple Inc. filed on January 15, 2024 and acquired a startup.`

	es := ExtractEntities(text, DocFiling10K)

	types := make(map[EntityType]bool)
	for _, e := range es.Entities {
		types[e.Type] = true
	}
	if !types[EntityCompany] {
		t.Error("expected company entity")
	}
	if !types[EntityDate] {
		t.Error("expected date entity")
	}
	if !types[EntityEvent] {
		t.Error("expected event entity")
	}
}

// ------------------------------------------------
// Mention tracking
// ------------------------------------------------

func TestMentionPositions(t *testing.T) {
	text := "Apple Inc. is great. Apple Inc. is innovative."
	es := ExtractEntities(text, DocNews)

	for _, e := range es.Entities {
		if e.Type == EntityCompany && e.Name == "Apple Inc." {
			for _, m := range e.Mentions {
				if m.StartPos < 0 || m.EndPos <= m.StartPos {
					t.Errorf("invalid mention positions: start=%d end=%d", m.StartPos, m.EndPos)
				}
				if m.EndPos > len(text) {
					t.Errorf("mention end %d exceeds text length %d", m.EndPos, len(text))
				}
				// Verify the mention text matches the text at those positions.
				if m.Text != "" {
					actual := text[m.StartPos:m.EndPos]
					if actual != m.Text {
						t.Errorf("mention text %q does not match text[%d:%d]=%q",
							m.Text, m.StartPos, m.EndPos, actual)
					}
				}
			}
			return
		}
	}
	t.Error("expected Apple Inc. entity")
}

// ------------------------------------------------
// Document type handling
// ------------------------------------------------

func TestDocTypeAffectsPersonConfidence(t *testing.T) {
	text := "CEO John Smith announced the partnership."

	es10K := ExtractEntities(text, DocFiling10K)
	esNews := ExtractEntities(text, DocNews)

	var conf10K, confNews float64
	for _, e := range es10K.Entities {
		if e.Type == EntityPerson && e.Name == "John Smith" {
			conf10K = e.Confidence
		}
	}
	for _, e := range esNews.Entities {
		if e.Type == EntityPerson && e.Name == "John Smith" {
			confNews = e.Confidence
		}
	}

	if conf10K == 0 {
		t.Fatal("expected person entity in 10-K doc")
	}
	if confNews == 0 {
		t.Fatal("expected person entity in news doc")
	}
	// 10-K filings should get higher confidence for person extraction.
	if conf10K <= confNews {
		t.Errorf("10-K confidence (%f) should be > news confidence (%f)", conf10K, confNews)
	}
}

// ------------------------------------------------
// Full pipeline integration
// ------------------------------------------------

func TestFullPipelineSEC10K(t *testing.T) {
	text := `ANNUAL REPORT PURSUANT TO SECTION 13 OR 15(d) OF THE SECURITIES EXCHANGE ACT OF 1934

For the fiscal year ended September 30, 2023

Apple Inc.
One Apple Park Way
Cupertino, California 95014

ITEM 1. BUSINESS

Apple Inc. ("Apple" or the "Company") designs, manufactures, and markets
smartphones, personal computers, tablets, wearables and accessories. The
Company's total revenue was $383.3 billion for fiscal year 2023, a decrease
from $394.3 billion in fiscal year 2022.

Products and Services

iPhone revenue was $200.6 billion. Mac revenue was $29.4 billion. iPad
revenue was $28.3 billion. Services revenue was $85.2 billion.

CEO Tim Cook and CFO Luca Maestri discussed these results during the
earnings call. The Company acquired several smaller companies during the year.

$AAPL shares traded on (NASDAQ: AAPL) throughout the period.

The Board of Directors includes Chairman Arthur Levinson, Director Andrea Jung,
and Director Al Gore.

On January 15, 2024 the company announced a workforce reduction affecting
approximately 2,000 employees.`

	es := ExtractEntities(text, DocFiling10K)

	// Verify we extracted all entity types.
	typeCounts := make(map[EntityType]int)
	for _, e := range es.Entities {
		typeCounts[e.Type]++
	}

	if typeCounts[EntityCompany] == 0 {
		t.Error("expected at least one company entity")
	}
	if typeCounts[EntityPerson] == 0 {
		t.Error("expected at least one person entity")
	}
	if typeCounts[EntityMonetary] == 0 {
		t.Error("expected at least one monetary entity")
	}
	if typeCounts[EntityDate] == 0 {
		t.Error("expected at least one date entity")
	}
	if typeCounts[EntityEvent] == 0 {
		t.Error("expected at least one event entity")
	}

	// Verify Apple is deduplicated.
	appleCount := 0
	for _, e := range es.Entities {
		if e.Type == EntityCompany && e.Name == "Apple Inc." {
			appleCount++
		}
	}
	if appleCount != 1 {
		t.Errorf("expected exactly 1 Apple Inc. entity after dedup, got %d", appleCount)
	}

	// Verify specific people were found.
	wantPeople := []string{"Tim Cook", "Luca Maestri", "Arthur Levinson"}
	for _, want := range wantPeople {
		found := false
		for _, e := range es.Entities {
			if e.Type == EntityPerson && e.Name == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected person %q in full pipeline", want)
		}
	}

	// Verify workforce reduction event.
	reductionFound := false
	for _, e := range es.Entities {
		if e.Type == EntityEvent && e.Name == "Workforce Reduction" {
			reductionFound = true
			break
		}
	}
	if !reductionFound {
		events := entityNames(es, EntityEvent)
		t.Errorf("expected Workforce Reduction event, got: %v", events)
	}
}

func TestFullPipelineTranscript(t *testing.T) {
	text := `EARNINGS CALL TRANSCRIPT - Q4 2023

Good afternoon. CEO Satya Nadella here with CFO Amy Hood to discuss
Microsoft Corporation's fourth quarter results.

Revenue for Q4 2023 was $56.2 billion, up 8% year-over-year.
Operating income was $24.3 billion. Azure revenue grew 29%.

We acquired Activision Blizzard Inc. for $68.7 billion, the largest
acquisition in gaming history. This merged with our existing Xbox division.

Mr. Brad Smith, Vice Chairman, will address regulatory matters.
Dr. Kevin Scott leads our AI initiatives.

As of 2023-06-30, total assets were $411.9 billion.
$MSFT closed the quarter at $340.54 per share.`

	es := ExtractEntities(text, DocTranscript)

	// Should find Microsoft.
	msftFound := false
	for _, e := range es.Entities {
		if e.Type == EntityCompany && e.Name == "Microsoft Corporation" {
			msftFound = true
			break
		}
	}
	if !msftFound {
		t.Error("expected Microsoft Corporation in transcript")
	}

	// Should find people.
	wantPeople := []string{"Satya Nadella", "Amy Hood", "Brad Smith"}
	for _, want := range wantPeople {
		found := false
		for _, e := range es.Entities {
			if e.Type == EntityPerson && e.Name == want {
				found = true
				break
			}
		}
		if !found {
			names := entityNames(es, EntityPerson)
			t.Errorf("expected person %q in transcript, got: %v", want, names)
		}
	}

	// Should find acquisition event.
	acqFound := false
	for _, e := range es.Entities {
		if e.Type == EntityEvent && e.Name == "Acquisition" {
			acqFound = true
			break
		}
	}
	if !acqFound {
		events := entityNames(es, EntityEvent)
		t.Errorf("expected Acquisition event, got: %v", events)
	}
}

func TestFullPipelineNewsArticle(t *testing.T) {
	text := `Tesla Inc. ($TSLA) announced a 3-for-1 stock split effective August 25, 2022.
CEO Elon Musk said the split would make shares more accessible to retail investors.
Tesla, Inc. reported Q2 2022 revenue of $16.9 billion, up 42% year-over-year.
The company also disclosed a data breach affecting customer records in California.`

	es := ExtractEntities(text, DocNews)

	// Tesla should be deduplicated.
	teslaCount := 0
	for _, e := range es.Entities {
		if e.Type == EntityCompany && e.Name == "Tesla, Inc." {
			teslaCount++
		}
	}
	if teslaCount != 1 {
		t.Errorf("expected exactly 1 Tesla entity after dedup, got %d", teslaCount)
	}

	// Should find stock split event.
	splitFound := false
	for _, e := range es.Entities {
		if e.Type == EntityEvent && e.Name == "Stock Split" {
			splitFound = true
			break
		}
	}
	if !splitFound {
		events := entityNames(es, EntityEvent)
		t.Errorf("expected Stock Split event, got: %v", events)
	}
}

// ------------------------------------------------
// Edge cases
// ------------------------------------------------

func TestEmptyInput(t *testing.T) {
	es := ExtractEntities("", DocNews)
	if len(es.Entities) != 0 {
		t.Errorf("expected 0 entities for empty input, got %d", len(es.Entities))
	}
}

func TestNoEntitiesInPlainText(t *testing.T) {
	text := "the quick brown fox jumps over the lazy dog"
	es := ExtractEntities(text, DocNews)
	if len(es.Entities) != 0 {
		t.Errorf("expected 0 entities for plain text, got %d", len(es.Entities))
	}
}

func TestNestedEntityMentions(t *testing.T) {
	// Text where company and monetary entities overlap contextually.
	text := `Apple Inc. reported revenue of $383.3 billion. CEO Tim Cook attributed
the growth to Apple's services segment.`

	es := ExtractEntities(text, DocFiling10K)

	hasCompany := false
	hasMonetary := false
	hasPerson := false
	for _, e := range es.Entities {
		switch e.Type {
		case EntityCompany:
			if e.Name == "Apple Inc." {
				hasCompany = true
			}
		case EntityMonetary:
			hasMonetary = true
		case EntityPerson:
			if e.Name == "Tim Cook" {
				hasPerson = true
			}
		}
	}
	if !hasCompany {
		t.Error("expected Apple Inc. company entity")
	}
	if !hasMonetary {
		t.Error("expected monetary entity")
	}
	if !hasPerson {
		t.Error("expected Tim Cook person entity")
	}
}

func TestEntitySetSortedByFirstMention(t *testing.T) {
	text := "CEO John Smith works at Microsoft Corporation which reported $1 billion revenue."
	es := ExtractEntities(text, DocNews)

	// Verify entities are sorted by first mention position.
	lastPos := -1
	for _, e := range es.Entities {
		if len(e.Mentions) == 0 {
			continue
		}
		pos := e.Mentions[0].StartPos
		if pos < lastPos {
			t.Errorf("entities not sorted by first mention: entity %q at pos %d follows pos %d",
				e.Name, pos, lastPos)
		}
		lastPos = pos
	}
}

func TestFormatMonetaryValue(t *testing.T) {
	tests := []struct {
		amount float64
		want   string
	}{
		{394.3e9, "$394.3 billion"},
		{97e6, "$97 million"},
		{50e3, "$50 thousand"},
		{1234, "$1234"},
		{1.2e12, "$1.2 trillion"},
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			got := formatMonetaryValue(tt.amount)
			if got != tt.want {
				t.Errorf("formatMonetaryValue(%g) = %q, want %q", tt.amount, got, tt.want)
			}
		})
	}
}

// ------------------------------------------------
// Helpers
// ------------------------------------------------

func containsAlias(aliases []string, want string) bool {
	for _, a := range aliases {
		if strings.EqualFold(a, want) {
			return true
		}
	}
	return false
}

func entityNames(es *EntitySet, typ EntityType) []string {
	var names []string
	for _, e := range es.Entities {
		if e.Type == typ {
			names = append(names, e.Name)
		}
	}
	return names
}

func floatClose(a, b, tolerance float64) bool {
	if a == b {
		return true
	}
	diff := a - b
	if diff < 0 {
		diff = -diff
	}
	return diff <= tolerance
}
