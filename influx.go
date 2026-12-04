package main

import (
	"context"
	"fmt"
	"log"
	"time"

	influxdb2 "github.com/influxdata/influxdb-client-go/v2"
	"github.com/influxdata/influxdb-client-go/v2/api"
	"github.com/influxdata/influxdb-client-go/v2/api/write"
)

var influxClient influxdb2.Client
var influxWriter api.WriteAPIBlocking

// initInflux creates the single InfluxDB client shared by the poller, backfill and MQTT listener.
func initInflux() {
	influxClient = influxdb2.NewClient(influxDbUrl, influxDbToken)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	health, err := influxClient.Health(ctx)
	if err != nil {
		log.Fatalf("Can't reach InfluxDB at %s: %v", influxDbUrl, err)
	}
	fmt.Printf("InfluxDB health: %s\n", health.Status)

	influxWriter = influxClient.WriteAPIBlocking(influxDbOrg, influxDbBucket)
}

func closeInflux() {
	if influxClient != nil {
		influxClient.Close()
	}
}

// writePoints writes a batch of points and returns any error from InfluxDB.
func writePoints(points []*write.Point) error {
	if len(points) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return influxWriter.WritePoint(ctx, points...)
}
