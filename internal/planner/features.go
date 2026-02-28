package planner

import (
	"math"
	"strings"
	"unicode"
)

// Corpus holds TF-IDF statistics built from mission service use cases.
type Corpus struct {
	Documents []Document
	TermDF    map[string]int     // term → document frequency
	IDF       map[string]float64 // term → log(N/df)
	NumDocs   int
}

// Document represents one use case's text as a bag of terms.
type Document struct {
	Service  string
	UCTitle  string
	TermFreq map[string]float64 // term → normalized TF
	RawText  string
}

// stopWords is a minimal set of English stop words for filtering.
var stopWords = map[string]bool{
	"a": true, "an": true, "the": true, "and": true, "or": true,
	"is": true, "are": true, "was": true, "were": true, "be": true,
	"been": true, "being": true, "have": true, "has": true, "had": true,
	"do": true, "does": true, "did": true, "will": true, "would": true,
	"could": true, "should": true, "may": true, "might": true, "shall": true,
	"can": true, "to": true, "of": true, "in": true, "for": true,
	"on": true, "with": true, "at": true, "by": true, "from": true,
	"as": true, "into": true, "through": true, "during": true, "before": true,
	"after": true, "above": true, "below": true, "between": true,
	"it": true, "its": true, "this": true, "that": true, "these": true,
	"those": true, "he": true, "she": true, "they": true, "we": true,
	"you": true, "i": true, "me": true, "my": true, "our": true,
	"your": true, "his": true, "her": true, "their": true,
	"not": true, "no": true, "but": true, "if": true, "so": true,
	"than": true, "too": true, "very": true, "just": true, "about": true,
	"up": true, "out": true, "all": true, "each": true, "every": true,
	"any": true, "both": true, "more": true, "most": true, "other": true,
	"some": true, "such": true, "only": true, "same": true, "also": true,
}

// tokenize lowercases text, strips punctuation, splits on whitespace,
// and removes stop words. Tokens shorter than 2 chars are dropped.
func tokenize(text string) []string {
	// Replace punctuation with spaces
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' {
			return unicode.ToLower(r)
		}
		return ' '
	}, text)

	words := strings.Fields(cleaned)
	var tokens []string
	for _, w := range words {
		if len(w) < 2 {
			continue
		}
		if stopWords[w] {
			continue
		}
		tokens = append(tokens, w)
	}
	return tokens
}

// BuildCorpus constructs a TF-IDF corpus from mission services.
// Each use case (Problem + Solution text) becomes one document.
func BuildCorpus(services []MissionService, lens string) *Corpus {
	var docs []Document

	for _, svc := range services {
		var useCases []MissionUseCase
		var lensData MissionLens
		switch lens {
		case "finance":
			useCases = svc.UseCases.Finance
			lensData = svc.Finance
		default:
			useCases = svc.UseCases.Tech
			lensData = svc.Tech
		}

		// Add intro text (Problem + Solution + Steps) as a TF-IDF document
		introText := lensData.Problem + " " + lensData.Solution
		for _, step := range lensData.Steps {
			introText += " " + step.Desc
		}
		introTokens := tokenize(introText)
		if len(introTokens) > 0 {
			rawTF := make(map[string]int)
			for _, t := range introTokens {
				rawTF[t]++
			}
			nTokens := float64(len(introTokens))
			termFreq := make(map[string]float64, len(rawTF))
			for term, count := range rawTF {
				termFreq[term] = float64(count) / nTokens
			}
			docs = append(docs, Document{
				Service:  svc.Key,
				UCTitle:  lensData.Name + " (Intro)",
				TermFreq: termFreq,
				RawText:  introText,
			})
		}

		for _, uc := range useCases {
			text := uc.Problem + " " + uc.Solution
			tokens := tokenize(text)
			if len(tokens) == 0 {
				continue
			}

			// Count raw term frequencies
			rawTF := make(map[string]int)
			for _, t := range tokens {
				rawTF[t]++
			}

			// Normalize TF by document length
			nTokens := float64(len(tokens))
			termFreq := make(map[string]float64, len(rawTF))
			for term, count := range rawTF {
				termFreq[term] = float64(count) / nTokens
			}

			docs = append(docs, Document{
				Service:  svc.Key,
				UCTitle:  uc.Title,
				TermFreq: termFreq,
				RawText:  text,
			})
		}
	}

	// Compute document frequency per term
	termDF := make(map[string]int)
	for _, doc := range docs {
		for term := range doc.TermFreq {
			termDF[term]++
		}
	}

	// Compute IDF: log(N / df)
	numDocs := len(docs)
	idf := make(map[string]float64, len(termDF))
	if numDocs > 0 {
		n := float64(numDocs)
		for term, df := range termDF {
			idf[term] = math.Log(n / float64(df))
		}
	}

	return &Corpus{
		Documents: docs,
		TermDF:    termDF,
		IDF:       idf,
		NumDocs:   numDocs,
	}
}

// TFIDF returns the TF-IDF score for a term in a specific document.
func (c *Corpus) TFIDF(term string, docIdx int) float64 {
	if docIdx < 0 || docIdx >= len(c.Documents) {
		return 0
	}
	tf := c.Documents[docIdx].TermFreq[term]
	return tf * c.IDF[term]
}

// TermWeight computes the mean TF-IDF across all terms in a phrase,
// averaged across all documents where those terms appear.
func (c *Corpus) TermWeight(phrase string) float64 {
	tokens := tokenize(phrase)
	if len(tokens) == 0 {
		return 0
	}

	sum := 0.0
	count := 0
	for _, token := range tokens {
		idf, ok := c.IDF[token]
		if !ok {
			continue
		}
		// Average TF across docs that contain the term
		tfSum := 0.0
		nDocs := 0
		for _, doc := range c.Documents {
			if tf, ok := doc.TermFreq[token]; ok {
				tfSum += tf
				nDocs++
			}
		}
		if nDocs > 0 {
			avgTF := tfSum / float64(nDocs)
			sum += avgTF * idf
			count++
		}
	}

	if count == 0 {
		return 0
	}
	return sum / float64(count)
}

// ModulateConfidence adjusts a triple's confidence using TF-IDF weight.
// confidence_new = conf * (1 + alpha * normalized_tfidf_weight)
// The result is clamped to [0, 1].
// Boilerplate terms (high DF) produce minimal boost; distinctive terms upweight.
func (c *Corpus) ModulateConfidence(t *Triple, alpha float64) float64 {
	if c.NumDocs == 0 || alpha == 0 {
		return t.Confidence
	}

	// Gather text from the triple's evidence and objects
	text := t.Evidence
	if text == "" {
		text = t.Input + " " + t.Action + " " + t.Output
	}

	weight := c.TermWeight(text)

	// Normalize weight: max possible TF-IDF ≈ log(N) when tf=1 and df=1
	maxIDF := math.Log(float64(c.NumDocs))
	if maxIDF <= 0 {
		maxIDF = 1
	}
	normalized := weight / maxIDF
	if normalized > 1 {
		normalized = 1
	}

	result := t.Confidence * (1 + alpha*normalized)
	if result > 1 {
		result = 1
	}
	if result < 0 {
		result = 0
	}
	return result
}
