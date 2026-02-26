package planner

import (
	"math"
	"sort"
)

// UseCaseMatch holds one scored match between a lead and a mission use case.
type UseCaseMatch struct {
	Service      string   `json:"service"`       // mission.js service key (risk, causal, secure, ...)
	UseCaseTitle string   `json:"use_case_title"` // use case title from mission.js
	Score        float64  `json:"score"`          // TF-IDF cosine similarity [0,1]
	MatchedTerms []string `json:"matched_terms"`  // top contributing terms
}

// TFIDFVector builds a TF-IDF weighted vector for arbitrary text using the corpus IDF.
// Terms not in the corpus IDF are assigned a maximum IDF (log(N+1)) to boost novel terms.
func (c *Corpus) TFIDFVector(text string) map[string]float64 {
	tokens := tokenize(text)
	if len(tokens) == 0 {
		return nil
	}

	// Count raw term frequencies
	rawTF := make(map[string]int)
	for _, t := range tokens {
		rawTF[t]++
	}

	// Normalize TF by document length and weight by IDF
	nTokens := float64(len(tokens))
	vec := make(map[string]float64, len(rawTF))
	for term, count := range rawTF {
		tf := float64(count) / nTokens
		idf, ok := c.IDF[term]
		if !ok {
			// Novel term: assign max IDF to preserve signal from domain-specific terms
			if c.NumDocs > 0 {
				idf = math.Log(float64(c.NumDocs + 1))
			} else {
				idf = 1.0
			}
		}
		vec[term] = tf * idf
	}

	return vec
}

// DocumentTFIDFVector returns the precomputed TF-IDF vector for a corpus document.
func (c *Corpus) DocumentTFIDFVector(docIdx int) map[string]float64 {
	if docIdx < 0 || docIdx >= len(c.Documents) {
		return nil
	}
	doc := c.Documents[docIdx]
	vec := make(map[string]float64, len(doc.TermFreq))
	for term, tf := range doc.TermFreq {
		vec[term] = tf * c.IDF[term]
	}
	return vec
}

// CosineSimilarity computes cosine similarity between two TF-IDF vectors.
// Returns 0 if either vector is nil or zero-magnitude.
func CosineSimilarity(a, b map[string]float64) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}

	dot := 0.0
	for term, va := range a {
		if vb, ok := b[term]; ok {
			dot += va * vb
		}
	}

	if dot == 0 {
		return 0
	}

	magA := 0.0
	for _, v := range a {
		magA += v * v
	}
	magB := 0.0
	for _, v := range b {
		magB += v * v
	}

	denom := math.Sqrt(magA) * math.Sqrt(magB)
	if denom == 0 {
		return 0
	}

	return dot / denom
}

// topContributingTerms returns the terms that contribute most to the cosine similarity,
// sorted by contribution descending. Returns at most n terms.
func topContributingTerms(a, b map[string]float64, n int) []string {
	type termScore struct {
		term  string
		score float64
	}
	var contributions []termScore
	for term, va := range a {
		if vb, ok := b[term]; ok {
			contributions = append(contributions, termScore{term, va * vb})
		}
	}
	sort.Slice(contributions, func(i, j int) bool {
		return contributions[i].score > contributions[j].score
	})
	result := make([]string, 0, n)
	for i := 0; i < n && i < len(contributions); i++ {
		result = append(result, contributions[i].term)
	}
	return result
}

// MatchTextToUseCases scores arbitrary text against all mission.js use cases.
// Returns top-k matches above threshold, sorted by score descending.
func MatchTextToUseCases(text string, corpus *Corpus, topK int, threshold float64) []UseCaseMatch {
	if corpus == nil || corpus.NumDocs == 0 {
		return nil
	}

	queryVec := corpus.TFIDFVector(text)
	if queryVec == nil {
		return nil
	}

	var matches []UseCaseMatch
	for i, doc := range corpus.Documents {
		docVec := corpus.DocumentTFIDFVector(i)
		score := CosineSimilarity(queryVec, docVec)
		if score >= threshold {
			matched := topContributingTerms(queryVec, docVec, 5)
			matches = append(matches, UseCaseMatch{
				Service:      doc.Service,
				UseCaseTitle: doc.UCTitle,
				Score:        score,
				MatchedTerms: matched,
			})
		}
	}

	sort.Slice(matches, func(i, j int) bool {
		return matches[i].Score > matches[j].Score
	})

	if topK > 0 && len(matches) > topK {
		matches = matches[:topK]
	}

	return matches
}

// MatchLeadToServices aggregates per-use-case matches into per-service scores.
// Returns a map of service key → max use-case score, for services with at least one match.
func MatchLeadToServices(matches []UseCaseMatch) map[string]float64 {
	services := make(map[string]float64)
	for _, m := range matches {
		if m.Score > services[m.Service] {
			services[m.Service] = m.Score
		}
	}
	return services
}
