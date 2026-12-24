package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/go-logr/logr"
	"github.com/rahmankhanjohn/keda-cost-scaler/pkg/scaler"
)

func main() {
	queryEndpoint := flag.String("query-endpoint", "", "OpenCost/Prometheus API endpoint for cost data")
	query := flag.String("query", "", "PromQL query to fetch cost metrics")
	costThreshold := flag.Float64("cost-threshold", 100.0, "Cost threshold in USD/hour to scale out")
	activationCost := flag.Float64("activation-cost", 10.0, "Activation cost in USD/hour below which to scale to zero")
	namespace := flag.String("namespace", "", "Kubernetes namespace to filter costs by")
	groupBy := flag.String("group-by", "namespace", "Label to group costs by")
	configFile := flag.String("config", "", "Path to JSON config file (overrides flags)")
	flag.Parse()

	var meta scaler.CostMetadata

	if *configFile != "" {
		data, err := os.ReadFile(*configFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error reading config file: %v\n", err)
			os.Exit(1)
		}
		if err := json.Unmarshal(data, &meta); err != nil {
			fmt.Fprintf(os.Stderr, "error parsing config file: %v\n", err)
			os.Exit(1)
		}
	} else {
		meta = scaler.CostMetadata{
			QueryEndpoint:  *queryEndpoint,
			Query:          *query,
			CostThreshold:  *costThreshold,
			ActivationCost: *activationCost,
			Namespace:      *namespace,
			GroupBy:        *groupBy,
		}
	}

	s, err := scaler.NewCostScaler(&meta, logr.Discard())
	if err != nil {
		fmt.Fprintf(os.Stderr, "error creating cost scaler: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("KEDA Cost Scaler started\n")
	fmt.Printf("  Query endpoint: %s\n", meta.QueryEndpoint)
	fmt.Printf("  Query: %s\n", meta.Query)
	fmt.Printf("  Cost threshold: %.2f USD/hour\n", meta.CostThreshold)
	fmt.Printf("  Activation cost: %.2f USD/hour\n", meta.ActivationCost)
	fmt.Printf("  Group by: %s\n", meta.GroupBy)

	// In a real KEDA deployment, this would be called by the KEDA operator
	// via the external metrics server. Here we just demonstrate the scaler works.
	_ = s
}
