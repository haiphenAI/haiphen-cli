package planner

import (
	"encoding/json"
	"math"
)

// Tensor3 is a 3-mode binary tensor: Service × Action × Object.
type Tensor3 struct {
	Data     []float64 `json:"data"`     // flattened S×A×O
	DimS     int       `json:"dim_s"`    // number of services
	DimA     int       `json:"dim_a"`    // number of actions
	DimO     int       `json:"dim_o"`    // number of objects
	Services []string  `json:"services"` // index → service name
	Actions  []string  `json:"actions"`  // index → action name
	Objects  []string  `json:"objects"`  // index → object name
}

// TuckerResult holds the decomposition returned by Python.
type TuckerResult struct {
	RankS             int                  `json:"rank_s"`
	RankA             int                  `json:"rank_a"`
	RankO             int                  `json:"rank_o"`
	US                [][]float64          `json:"U_s"`
	UA                [][]float64          `json:"U_a"`
	UO                [][]float64          `json:"U_o"`
	G                 [][][]float64        `json:"G"`
	ExplainedVariance float64              `json:"explained_variance"`
	CoordinateLabels  []string             `json:"coordinate_labels"`
	SingularValues    map[string][]float64 `json:"singular_values,omitempty"`
	// Dimension names from the tensor used for decomposition.
	// Set by the pipeline so downstream code maps matrix indices to names.
	ServiceNames []string `json:"service_names,omitempty"`
	ActionNames  []string `json:"action_names,omitempty"`
	ObjectNames  []string `json:"object_names,omitempty"`
}

// SpectrumResult holds SVD singular value spectra per mode.
type SpectrumResult struct {
	SingularValues map[string][]float64 `json:"singular_values"`
}

// BuildTensor constructs a 3-mode binary tensor from a TripleSet.
// T[s,a,o] = 1 if service s performs action a on object o, else 0.
func BuildTensor(triples *TripleSet) *Tensor3 {
	sIdx := indexMap(triples.Services)
	aIdx := indexMap(triples.Actions)
	oIdx := indexMap(triples.Objects)

	dimS := len(triples.Services)
	dimA := len(triples.Actions)
	dimO := len(triples.Objects)

	data := make([]float64, dimS*dimA*dimO)

	for _, t := range triples.Triples {
		si, sok := sIdx[t.Service]
		ai, aok := aIdx[t.Action]
		if !sok || !aok {
			continue
		}

		// Set T[s,a,input] = 1
		if oi, ok := oIdx[t.Input]; ok {
			idx := si*dimA*dimO + ai*dimO + oi
			data[idx] = 1.0
		}
		// Set T[s,a,output] = 1
		if oi, ok := oIdx[t.Output]; ok {
			idx := si*dimA*dimO + ai*dimO + oi
			data[idx] = 1.0
		}
	}

	return &Tensor3{
		Data:     data,
		DimS:     dimS,
		DimA:     dimA,
		DimO:     dimO,
		Services: triples.Services,
		Actions:  triples.Actions,
		Objects:  triples.Objects,
	}
}

// ToJSON serializes the tensor for the Python bridge.
func (t *Tensor3) ToJSON() ([]byte, error) {
	return json.Marshal(t)
}

// Decompose performs Tucker HOSVD decomposition using the Go-native backend.
// Ranks are auto-selected from the singular value spectrum.
func (t *Tensor3) Decompose() (*TuckerResult, error) {
	ranks := autoSelectRanks(t)
	return hosvd(t, ranks)
}

// Analyze returns SVD singular value spectra per mode using the Go-native backend.
func (t *Tensor3) Analyze() (*SpectrumResult, error) {
	return svdSpectra(t)
}

// DecomposeWithRanks performs Tucker HOSVD with explicit rank overrides.
func (t *Tensor3) DecomposeWithRanks(ranks [3]int) (*TuckerResult, error) {
	return hosvd(t, ranks)
}

// DecomposeOrSkip runs Tucker decomposition, returning nil on any error.
// This allows the pipeline to degrade gracefully (coordinates are derived from
// DAG scoring alone, Tucker adds refinement).
func (t *Tensor3) DecomposeOrSkip() *TuckerResult {
	result, err := t.Decompose()
	if err != nil {
		return nil
	}
	return result
}

// Density returns the fraction of non-zero entries.
func (t *Tensor3) Density() float64 {
	if len(t.Data) == 0 {
		return 0
	}
	nonZero := 0
	for _, v := range t.Data {
		if v != 0 {
			nonZero++
		}
	}
	return float64(nonZero) / float64(len(t.Data))
}

// BuildWeightedTensor constructs a 3-mode tensor using confidence weights.
// T[s,a,o] = max(confidence) across all triples mapping to that cell.
func BuildWeightedTensor(triples *TripleSet) *Tensor3 {
	sIdx := indexMap(triples.Services)
	aIdx := indexMap(triples.Actions)
	oIdx := indexMap(triples.Objects)

	dimS := len(triples.Services)
	dimA := len(triples.Actions)
	dimO := len(triples.Objects)

	data := make([]float64, dimS*dimA*dimO)

	for _, t := range triples.Triples {
		si, sok := sIdx[t.Service]
		ai, aok := aIdx[t.Action]
		if !sok || !aok {
			continue
		}

		conf := t.Confidence
		if conf <= 0 {
			conf = 1.0
		}

		if oi, ok := oIdx[t.Input]; ok {
			idx := si*dimA*dimO + ai*dimO + oi
			if conf > data[idx] {
				data[idx] = conf
			}
		}
		if oi, ok := oIdx[t.Output]; ok {
			idx := si*dimA*dimO + ai*dimO + oi
			if conf > data[idx] {
				data[idx] = conf
			}
		}
	}

	return &Tensor3{
		Data:     data,
		DimS:     dimS,
		DimA:     dimA,
		DimO:     dimO,
		Services: triples.Services,
		Actions:  triples.Actions,
		Objects:  triples.Objects,
	}
}

// EnrichmentConfig controls the opt-in enrichment pipeline.
// When Enabled is false (the default), existing behavior is unchanged.
type EnrichmentConfig struct {
	Enabled          bool    // master switch (default false)
	TFIDFAlpha       float64 // TF-IDF modulation strength (default 0.3)
	VerbMinSim       float64 // soft verb similarity threshold (default 0.6)
	ObjectMinSim     float64 // soft object similarity threshold (default 0.5)
	AggregationDecay float64 // sum decay factor for dedup (default 0.7)
}

// DefaultEnrichmentConfig returns the default enrichment configuration (enabled).
func DefaultEnrichmentConfig() EnrichmentConfig {
	return EnrichmentConfig{
		Enabled:          true,
		TFIDFAlpha:       0.3,
		VerbMinSim:       0.6,
		ObjectMinSim:     0.5,
		AggregationDecay: 0.7,
	}
}

// BuildEnrichedTensor constructs a 3-mode tensor using TF-IDF modulated confidences
// and sum-with-decay aggregation instead of max.
// T[s,a,o] = sum_i(conf_i * decay^i) — three triples hitting the same cell produce
// a higher value than one triple, with diminishing returns.
func BuildEnrichedTensor(triples *TripleSet, cfg EnrichmentConfig) *Tensor3 {
	sIdx := indexMap(triples.Services)
	aIdx := indexMap(triples.Actions)
	oIdx := indexMap(triples.Objects)

	dimS := len(triples.Services)
	dimA := len(triples.Actions)
	dimO := len(triples.Objects)

	decay := cfg.AggregationDecay
	if decay <= 0 || decay >= 1 {
		decay = 0.7
	}

	// Collect all (cell → confidences) for sum-with-decay aggregation
	type cellIdx = int
	cellHits := make(map[cellIdx][]float64)

	for _, t := range triples.Triples {
		si, sok := sIdx[t.Service]
		ai, aok := aIdx[t.Action]
		if !sok || !aok {
			continue
		}

		conf := t.Confidence
		if conf <= 0 {
			conf = 1.0
		}

		if oi, ok := oIdx[t.Input]; ok {
			idx := si*dimA*dimO + ai*dimO + oi
			cellHits[idx] = append(cellHits[idx], conf)
		}
		if oi, ok := oIdx[t.Output]; ok {
			idx := si*dimA*dimO + ai*dimO + oi
			cellHits[idx] = append(cellHits[idx], conf)
		}
	}

	// Aggregate: sort descending, then sum_i(conf_i * decay^i)
	data := make([]float64, dimS*dimA*dimO)
	for idx, confs := range cellHits {
		// Sort descending
		for i := 0; i < len(confs); i++ {
			for j := i + 1; j < len(confs); j++ {
				if confs[j] > confs[i] {
					confs[i], confs[j] = confs[j], confs[i]
				}
			}
		}
		sum := 0.0
		for i, c := range confs {
			sum += c * math.Pow(decay, float64(i))
		}
		data[idx] = sum
	}

	return &Tensor3{
		Data:     data,
		DimS:     dimS,
		DimA:     dimA,
		DimO:     dimO,
		Services: triples.Services,
		Actions:  triples.Actions,
		Objects:  triples.Objects,
	}
}

func indexMap(keys []string) map[string]int {
	m := make(map[string]int, len(keys))
	for i, k := range keys {
		m[k] = i
	}
	return m
}

// findTuckerScript is deprecated — Go-native HOSVD replaces the Python bridge.
// Kept as a no-op reference; tucker_bridge.py remains on disk as documentation.
// func findTuckerScript() string { ... }
