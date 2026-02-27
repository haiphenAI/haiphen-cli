package planner

import (
	"strings"
	"testing"
)

func TestLocalPythonBackend_ImplementsInterface(t *testing.T) {
	var _ TuckerBackend = NewLocalPythonBackend()
}

func TestRemoteHTTPBackend_ImplementsInterface(t *testing.T) {
	var _ TuckerBackend = NewRemoteHTTPBackend("http://localhost:8080", "key")
}

func TestRemoteHTTPBackend_Decompose_ReturnsError(t *testing.T) {
	backend := NewRemoteHTTPBackend("http://example.com", "key")
	_, err := backend.Decompose(&Tensor3{}, [3]int{2, 2, 2})
	if err == nil {
		t.Error("expected error from stub remote backend")
	}
	if !strings.Contains(err.Error(), "not configured") {
		t.Errorf("error should mention 'not configured', got: %v", err)
	}
}

func TestRemoteHTTPBackend_Analyze_ReturnsError(t *testing.T) {
	backend := NewRemoteHTTPBackend("http://example.com", "key")
	_, err := backend.Analyze(&Tensor3{})
	if err == nil {
		t.Error("expected error from stub remote backend")
	}
}
