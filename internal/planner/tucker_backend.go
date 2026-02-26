package planner

import "fmt"

// TuckerBackend abstracts the compute backend for Tucker decomposition.
// At current scale (672 cells) the Python subprocess is fast enough.
// This interface prepares for scaling to GPU or Cloud Run backends.
type TuckerBackend interface {
	// Decompose runs Tucker HOSVD with specified ranks.
	Decompose(tensor *Tensor3, ranks [3]int) (*TuckerResult, error)
	// Analyze returns SVD spectra without full decomposition.
	Analyze(tensor *Tensor3) (*SpectrumResult, error)
}

// LocalPythonBackend wraps the existing Python subprocess logic.
type LocalPythonBackend struct{}

// NewLocalPythonBackend creates a backend using local Python.
func NewLocalPythonBackend() *LocalPythonBackend {
	return &LocalPythonBackend{}
}

func (b *LocalPythonBackend) Decompose(tensor *Tensor3, ranks [3]int) (*TuckerResult, error) {
	return tensor.DecomposeWithRanks(ranks)
}

func (b *LocalPythonBackend) Analyze(tensor *Tensor3) (*SpectrumResult, error) {
	return tensor.Analyze()
}

// RemoteHTTPBackend is a stub for future Cloud Run deployment.
// Defines the contract for when tensors grow large enough to warrant GCP compute.
type RemoteHTTPBackend struct {
	URL     string
	APIKey  string
}

// NewRemoteHTTPBackend creates a stub remote backend.
func NewRemoteHTTPBackend(url, apiKey string) *RemoteHTTPBackend {
	return &RemoteHTTPBackend{URL: url, APIKey: apiKey}
}

func (b *RemoteHTTPBackend) Decompose(tensor *Tensor3, ranks [3]int) (*TuckerResult, error) {
	return nil, fmt.Errorf("remote Tucker backend not configured (would POST to %s/decompose)", b.URL)
}

func (b *RemoteHTTPBackend) Analyze(tensor *Tensor3) (*SpectrumResult, error) {
	return nil, fmt.Errorf("remote Tucker backend not configured (would POST to %s/analyze)", b.URL)
}

// GoNativeBackend implements Tucker HOSVD in pure Go using power iteration
// eigendecomposition. No Python dependency. Suitable for tensor sizes up to
// ~25×25×25 (typical pipeline output).
type GoNativeBackend struct{}

// NewGoNativeBackend creates a backend using the Go-native HOSVD implementation.
func NewGoNativeBackend() *GoNativeBackend {
	return &GoNativeBackend{}
}

func (b *GoNativeBackend) Decompose(tensor *Tensor3, ranks [3]int) (*TuckerResult, error) {
	return hosvd(tensor, ranks)
}

func (b *GoNativeBackend) Analyze(tensor *Tensor3) (*SpectrumResult, error) {
	return svdSpectra(tensor)
}
