/*
Copyright 2024 The KEDA Authors

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// This scaler scales based on cost metrics from OpenCost or Prometheus.
// It follows the "build from your own problem" philosophy: scale based on
// actual cost, not just request rate. When cost exceeds a threshold, scale
// out to add capacity; when cost drops below activation threshold, scale in.
//
// Additional modes supported:
//   - RabbitMQQueueDepth: scale based on RabbitMQ queue depth (cost-aware queue pressure)
//   - RabbitMQConsumerCount: scale based on active consumer count (cost-optimization lever)

package scaler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/go-logr/logr"
	v2 "k8s.io/api/autoscaling/v2"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/metrics/pkg/apis/external_metrics"
)

const (
	costMetricType        = "External"
	defaultCostThreshold  = 100.0 // USD per hour
	defaultActivationCost = 10.0  // USD per hour
	defaultTimeout        = 10 * time.Second
	costScalerName        = "keda-cost-scaler"

	// RabbitMQ-specific constants
	defaultRabbitQueueDepth          = 20
	defaultRabbitConsumerActivation  = 2
)

type costScaler struct {
	metadata   *CostMetadata
	httpClient *http.Client
	logger     logr.Logger
	mu         sync.RWMutex
}

type CostMetadata struct {
	// QueryEndpoint for cost data (OpenCost API or Prometheus)
	QueryEndpoint string `json:"query_endpoint"`
	// Query to fetch cost (e.g., PromQL: sum(opencost_cluster_cpu_cost) by (namespace))
	Query string `json:"query"`
	// CostThreshold in USD/hour above which to scale out
	CostThreshold float64 `json:"cost_threshold"`
	// ActivationCost in USD/hour below which to scale to zero
	ActivationCost float64 `json:"activation_cost"`
	// Namespace to filter costs by
	Namespace string `json:"namespace"`
	// GroupBy label to group costs by (e.g., namespace, deployment)
	GroupBy string `json:"group_by"`

	// RabbitMQ-specific fields
	RabbitMQHost        string `json:"rabbitmq_host"`
	RabbitMQQueue       string `json:"rabbitmq_queue"`
	RabbitMQUsername    string `json:"rabbitmq_username"`
	RabbitMQPassword    string `json:"rabbitmq_password"`
	RabbitMQVhost       string `json:"rabbitmq_vhost"`
	RabbitMQMode        string `json:"rabbitmq_mode"` // "QueueDepth" or "ConsumerCount"
	RabbitMQQueueDepth  float64 `json:"rabbitmq_queue_depth"`
	RabbitMQMinConsumers float64 `json:"rabbitmq_min_consumers"`
}

type costQueryResult struct {
	Data struct {
		Result []struct {
			Value []interface{} `json:"value"`
		} `json:"result"`
	} `json:"data"`
}

// rabbitMQQueueInfo represents the subset of Rabbit API response we need
type rabbitMQQueueInfo struct {
	Consumers int `json:"consumers"`
	Messages  int `json:"messages"`
}

// NewCostScaler creates a new costScaler
func NewCostScaler(metadata *CostMetadata, logger logr.Logger) (*costScaler, error) {
	if metadata == nil {
		return nil, errors.New("metadata cannot be nil")
	}

	if metadata.QueryEndpoint == "" {
		return nil, errors.New("query_endpoint must be specified")
	}
	if metadata.Query == "" {
		return nil, errors.New("query must be specified")
	}
	if metadata.CostThreshold <= 0 {
		metadata.CostThreshold = defaultCostThreshold
	}
	if metadata.ActivationCost < 0 {
		metadata.ActivationCost = defaultActivationCost
	}

	return &costScaler{
		metadata:   metadata,
		httpClient: &http.Client{Timeout: defaultTimeout},
		logger:     logger,
	}, nil
}

// GetMetricsAndActivity returns the current cost metric and whether scaling is active
func (s *costScaler) GetMetricsAndActivity(ctx context.Context, metricName string) ([]external_metrics.ExternalMetricValue, bool, error) {
	// Check for RabbitMQ mode first
	if s.hasRabbitMQMode() {
		return s.getRabbitMQMetricAndActivity(ctx, metricName)
	}

	cost, err := s.fetchCost(ctx)
	if err != nil {
		s.logger.Error(err, "error fetching cost metric")
		return nil, false, fmt.Errorf("error fetching cost: %w", err)
	}

	metric := external_metrics.ExternalMetricValue{
		MetricName: metricName,
		Value:      *resource.NewQuantity(int64(cost*1000), resource.DecimalSI),
		Timestamp:  metav1.Now(),
	}

	isActive := cost > s.metadata.ActivationCost

	return []external_metrics.ExternalMetricValue{metric}, isActive, nil
}

// getRabbitMQMetricAndActivity handles RabbitMQ-specific scaling modes
func (s *costScaler) getRabbitMQMetricAndActivity(ctx context.Context, metricName string) ([]external_metrics.ExternalMetricValue, bool, error) {
	queueDepth, consumerCount, err := s.fetchRabbitMQQueueInfo(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("error fetching RabbitMQ queue info: %w", err)
	}

	var metricValue float64
	var isActive bool

	switch s.metadata.RabbitMQMode {
	case "QueueDepth":
		metricValue = float64(queueDepth)
		// Scale out when queue depth exceeds threshold
		isActive = queueDepth > int64(s.metadata.RabbitMQQueueDepth)
		if s.metadata.RabbitMQQueueDepth == 0 {
			isActive = queueDepth > defaultRabbitQueueDepth
		}
	case "ConsumerCount":
		metricValue = float64(consumerCount)
		// Scale out when consumer count drops below minimum (reduce cost)
		minConsumers := s.metadata.RabbitMQMinConsumers
		if minConsumers == 0 {
			minConsumers = defaultRabbitConsumerActivation
		}
		isActive = consumerCount < int64(minConsumers)
	default:
		return nil, false, fmt.Errorf("invalid rabbitmq_mode: %s (must be QueueDepth or ConsumerCount)", s.metadata.RabbitMQMode)
	}

	metric := external_metrics.ExternalMetricValue{
		MetricName: metricName,
		Value:      *resource.NewQuantity(int64(metricValue*1000), resource.DecimalSI),
		Timestamp:  metav1.Now(),
	}

	return []external_metrics.ExternalMetricValue{metric}, isActive, nil
}

// GetMetricSpecForScaling returns the metric spec for the HPA
func (s *costScaler) GetMetricSpecForScaling(ctx context.Context) []v2.MetricSpec {
	targetMetricValue := resource.NewQuantity(int64(s.metadata.CostThreshold*1000), resource.DecimalSI)

	externalMetric := &v2.ExternalMetricSource{
		Metric: v2.MetricIdentifier{
			Name: generateMetricName(s.metadata.GroupBy),
		},
		Target: v2.MetricTarget{
			Type:         v2.AverageValueMetricType,
			AverageValue: targetMetricValue,
		},
	}

	return []v2.MetricSpec{
		{
			External: externalMetric,
			Type:     costMetricType,
		},
	}
}

// Close cleans up resources
func (s *costScaler) Close(ctx context.Context) error {
	return nil
}

// fetchCost queries the cost endpoint and returns the current cost in USD/hour
func (s *costScaler) fetchCost(ctx context.Context) (float64, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", s.metadata.QueryEndpoint, nil)
	if err != nil {
		return 0, fmt.Errorf("error creating request: %w", err)
	}

	q := req.URL.Query()
	q.Set("query", s.metadata.Query)
	req.URL.RawQuery = q.Encode()

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("error querying cost endpoint: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return 0, fmt.Errorf("cost endpoint returned HTTP %d: %s", resp.StatusCode, string(body))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, fmt.Errorf("error reading response: %w", err)
	}

	var result costQueryResult
	if err := json.Unmarshal(body, &result); err != nil {
		return 0, fmt.Errorf("error parsing cost response: %w", err)
	}

	if len(result.Data.Result) == 0 {
		return 0, nil
	}

	var totalCost float64
	for _, r := range result.Data.Result {
		if len(r.Value) >= 2 {
			if costStr, ok := r.Value[1].(string); ok {
				var cost float64
				if _, err := fmt.Sscanf(costStr, "%f", &cost); err == nil {
					totalCost += cost
				}
			}
		}
	}

	return totalCost, nil
}

// generateMetricName creates a metric name from the group-by label
func generateMetricName(groupBy string) string {
	if groupBy == "" {
		return "cost-per-hour"
	}
	return fmt.Sprintf("cost-per-hour-%s", groupBy)
}

// hasRabbitMQMode indicates if RabbitMQ-specific mode is configured
func (s *costScaler) hasRabbitMQMode() bool {
	return s.metadata.RabbitMQHost != "" && s.metadata.RabbitMQQueue != "" && s.metadata.RabbitMQMode != ""
}

// fetchRabbitMQQueueInfo fetches queue depth and consumer count from RabbitMQ management API
func (s *costScaler) fetchRabbitMQQueueInfo(ctx context.Context) (int64, int64, error) {
	// Default values
	queueDepth := int64(0)
	consumerCount := int64(0)

	// Build the management API URL
	vhost := s.metadata.RabbitMQVhost
	if vhost == "" {
		vhost = "/"
	}

	// URL encode the vhost
	apiURL := fmt.Sprintf("%s/api/queues/%s/%s",
		s.metadata.RabbitMQHost,
		url.QueryEscape(vhost),
		url.QueryEscape(s.metadata.RabbitMQQueue))

	req, err := http.NewRequestWithContext(ctx, "GET", apiURL, nil)
	if err != nil {
		return 0, 0, fmt.Errorf("error creating request: %w", err)
	}

	// Add basic auth if credentials provided
	if s.metadata.RabbitMQUsername != "" {
		req.SetBasicAuth(s.metadata.RabbitMQUsername, s.metadata.RabbitMQPassword)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return 0, 0, fmt.Errorf("error querying RabbitMQ API: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return 0, 0, fmt.Errorf("RabbitMQ API returned HTTP %d: %s", resp.StatusCode, string(body))
	}

	var info rabbitMQQueueInfo
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return 0, 0, fmt.Errorf("error parsing RabbitMQ response: %w", err)
	}

	return int64(info.Messages), int64(info.Consumers), nil
}
