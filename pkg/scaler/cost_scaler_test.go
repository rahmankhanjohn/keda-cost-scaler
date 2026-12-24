package scaler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-logr/logr"
	v2 "k8s.io/api/autoscaling/v2"
	"k8s.io/apimachinery/pkg/api/resource"
)

func TestNewCostScaler(t *testing.T) {
	tests := []struct {
		name    string
		meta    *CostMetadata
		wantErr bool
	}{
		{
			name:    "nil metadata",
			meta:    nil,
			wantErr: true,
		},
		{
			name: "empty endpoint",
			meta: &CostMetadata{
				QueryEndpoint: "",
				Query:         "sum(cost)",
			},
			wantErr: true,
		},
		{
			name: "empty query",
			meta: &CostMetadata{
				QueryEndpoint: "http://localhost:9090",
				Query:         "",
			},
			wantErr: true,
		},
		{
			name: "valid metadata",
			meta: &CostMetadata{
				QueryEndpoint:   "http://localhost:9090",
				Query:           "sum(cost)",
				CostThreshold:   50.0,
				ActivationCost:  5.0,
				Namespace:       "default",
				GroupBy:         "namespace",
			},
			wantErr: false,
		},
		{
			name: "valid metadata with defaults",
			meta: &CostMetadata{
				QueryEndpoint: "http://localhost:9090",
				Query:         "sum(cost)",
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewCostScaler(tt.meta, logr.Discard())
			if tt.wantErr && err == nil {
				t.Errorf("expected error but got nil")
			}
			if !tt.wantErr && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

func TestFetchCost(t *testing.T) {
	mockResponse := `{
		"data": {
			"result": [
				{
					"value": [1700000000, "150.5"]
				},
				{
					"value": [1700000000, "75.3"]
				}
			]
		}
	}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.RawQuery, "query=") {
			t.Errorf("expected query parameter, got: %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(mockResponse))
	}))
	defer srv.Close()

	meta := &CostMetadata{
		QueryEndpoint:  srv.URL,
		Query:          "sum(opencost_cluster_cpu_cost)",
		CostThreshold:  100.0,
		ActivationCost: 10.0,
	}

	s, err := NewCostScaler(meta, logr.Discard())
	if err != nil {
		t.Fatalf("failed to create scaler: %v", err)
	}

	cost, err := s.fetchCost(context.Background())
	if err != nil {
		t.Fatalf("fetchCost returned error: %v", err)
	}

	expected := 150.5 + 75.3
	if cost != expected {
		t.Errorf("expected cost %f, got %f", expected, cost)
	}
}

func TestFetchCostEmptyResult(t *testing.T) {
	mockResponse := `{"data": {"result": []}}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(mockResponse))
	}))
	defer srv.Close()

	meta := &CostMetadata{
		QueryEndpoint: srv.URL,
		Query:         "sum(cost)",
	}

	s, err := NewCostScaler(meta, logr.Discard())
	if err != nil {
		t.Fatalf("failed to create scaler: %v", err)
	}

	cost, err := s.fetchCost(context.Background())
	if err != nil {
		t.Fatalf("fetchCost returned error: %v", err)
	}
	if cost != 0 {
		t.Errorf("expected cost 0, got %f", cost)
	}
}

func TestGetMetricsAndActivity(t *testing.T) {
	mockResponse := `{
		"data": {
			"result": [
				{
					"value": [1700000000, "200.0"]
				}
			]
		}
	}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(mockResponse))
	}))
	defer srv.Close()

	meta := &CostMetadata{
		QueryEndpoint:  srv.URL,
		Query:          "sum(cost)",
		CostThreshold:  100.0,
		ActivationCost: 50.0,
	}

	s, err := NewCostScaler(meta, logr.Discard())
	if err != nil {
		t.Fatalf("failed to create scaler: %v", err)
	}

	metrics, isActive, err := s.GetMetricsAndActivity(context.Background(), "test-cost")
	if err != nil {
		t.Fatalf("GetMetricsAndActivity returned error: %v", err)
	}

	if len(metrics) != 1 {
		t.Fatalf("expected 1 metric, got %d", len(metrics))
	}

	if metrics[0].MetricName != "test-cost" {
		t.Errorf("expected metric name test-cost, got %s", metrics[0].MetricName)
	}

	if !isActive {
		t.Error("expected isActive to be true when cost > activation cost")
	}

	expectedValue := resource.MustParse("200000")
	if metrics[0].Value.Cmp(expectedValue) != 0 {
		t.Errorf("expected value %s, got %s", expectedValue.String(), metrics[0].Value.String())
	}
}

func TestGetMetricSpecForScaling(t *testing.T) {
	meta := &CostMetadata{
		QueryEndpoint:  "http://localhost:9090",
		Query:          "sum(cost)",
		CostThreshold:  75.0,
		ActivationCost: 10.0,
		GroupBy:        "namespace",
	}

	s, err := NewCostScaler(meta, logr.Discard())
	if err != nil {
		t.Fatalf("failed to create scaler: %v", err)
	}

	specs := s.GetMetricSpecForScaling(context.Background())
	if len(specs) != 1 {
		t.Fatalf("expected 1 spec, got %d", len(specs))
	}

	if specs[0].Type != v2.MetricSourceType("External") {
		t.Errorf("expected External metric type, got %s", specs[0].Type)
	}

	if specs[0].External == nil {
		t.Fatal("expected non-nil External metric source")
	}

	if specs[0].External.Metric.Name != "cost-per-hour-namespace" {
		t.Errorf("expected metric name cost-per-hour-namespace, got %s", specs[0].External.Metric.Name)
	}

	if specs[0].External.Target.AverageValue == nil {
		t.Fatal("expected non-nil AverageValue target")
	}

	expected := resource.MustParse("75000")
	if specs[0].External.Target.AverageValue.Cmp(expected) != 0 {
		t.Errorf("expected target value %s, got %s", expected.String(), specs[0].External.Target.AverageValue.String())
	}
}

func TestClose(t *testing.T) {
	meta := &CostMetadata{
		QueryEndpoint: "http://localhost:9090",
		Query:         "sum(cost)",
	}

	s, err := NewCostScaler(meta, logr.Discard())
	if err != nil {
		t.Fatalf("failed to create scaler: %v", err)
	}

	if err := s.Close(context.Background()); err != nil {
		t.Errorf("Close returned error: %v", err)
	}
}

func TestGenerateMetricName(t *testing.T) {
	if got := generateMetricName(""); got != "cost-per-hour" {
		t.Errorf("expected cost-per-hour, got %s", got)
	}
	if got := generateMetricName("namespace"); got != "cost-per-hour-namespace" {
		t.Errorf("expected cost-per-hour-namespace, got %s", got)
	}
}
