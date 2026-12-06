package main

import (
	"fmt"
	"log"
	"os"
	"time"
	_ "time/tzdata" // embed timezone data so Europe/London works in a minimal container

	"github.com/gin-gonic/gin"
)

// Glowmarkt state
var token string                    // Glowmarkt API token
var tokenExpiry int64               // Unix time the token expires
var gasConsumptionId string         // Id returned from the Virtual Entities API for gas Consumption
var gasCostId string                // Id returned from the Virtual Entities API for gas cost
var electricityConsumptionId string // Id returned from the Virtual Entities API for electricity Consumption
var electricityCostId string        // Id returned from the Virtual Entities API for electricity Cost
var catchupRequired bool            // Do we need to send a catchup to the API

// Configuration from environment variables
var influxDbToken string     // token to communicate with InfluxDb
var influxDbUrl string       // URL for InfluxDB
var influxDbOrg string       // InfluxDb organisation
var influxDbBucket string    // InfluxDb bucket
var glowUsername string      // Username for the Glow App
var glowPassword string      // Password for the Glow App
var defaultInterval int      // Interval to poll API in minutes. Minimum of 5
var latitude string          // Location for weather data (optional)
var longitude string         // Location for weather data (optional)
var localZone *time.Location // Timezone used for daily weather values
var mqttBroker string        // e.g. tcp://192.168.1.10:1883 (optional)
var mqttUsername string
var mqttPassword string
var mqttTopicPrefix string // Topic prefix the Glow display publishes under, default "glow"

// Constants
const baseUrl = "https://api.glowmarkt.com/api/v0-1/"
const authUrl = baseUrl + "auth"
const resourceUrl = baseUrl + "resource/"
const applicationId = "b0f1b774-a586-4f72-9edd-27ead8aa7a8d"

func main() {
	setRequiredEnvironmentVariables()

	initInflux()
	defer closeInflux()

	if err := getVirtualEntities(); err != nil {
		log.Fatal("ERROR: ", err)
	}

	// One-shot backfill mode: fetch the requested range, then exit.
	if from, to, ok := backfillRangeFromEnv(); ok {
		updateTariffs()
		failures := runBackfill(from, to)
		closeInflux()
		if len(failures) > 0 {
			os.Exit(1)
		}
		return
	}

	if mqttBroker != "" {
		startMqtt()
	}

	// Poll straight away, then every defaultInterval minutes.
	// Runs in a single goroutine so polls never overlap.
	go func() {
		pullRecentReadings()
		for range time.Tick(time.Duration(defaultInterval) * time.Minute) {
			pullRecentReadings()
		}
	}()

	r := gin.Default()
	r.POST("/catchup", postCatchup)
	r.GET("/catchup", getCatchup)
	r.POST("/metrics", returnMetricsData)

	fmt.Println("Listening for API requests (set PORT to change from 8080)")
	if err := r.Run(); err != nil {
		log.Fatalf("Can't start the HTTP server (is the port already in use? set PORT to change it): %v", err)
	}
}
