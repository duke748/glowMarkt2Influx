package main

import (
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"
)

const dateFmt = "2006-01-02"
const glowTimeFmt = "2006-01-02T15:04:05"

// getEnvVar returns a required environment variable, exiting if it is missing.
func getEnvVar(name string) string {
	v := os.Getenv(name)
	if v == "" {
		log.Fatal("Missing environment variable ", name)
	}
	logSetting(name, v)
	return v
}

// getOptionalEnvVar returns an environment variable, or fallback if it isn't set.
func getOptionalEnvVar(name, fallback string) string {
	v := os.Getenv(name)
	if v == "" {
		return fallback
	}
	logSetting(name, v)
	return v
}

// logSetting prints a setting at startup, hiding passwords and tokens.
func logSetting(name, value string) {
	lower := strings.ToLower(name)
	if strings.Contains(lower, "password") || strings.Contains(lower, "token") {
		value = "********"
	}
	fmt.Printf("%s = %s\n", name, value)
}

// roundCoordinate reads a latitude/longitude and rounds it to 2 decimal places (about 1km).
// Weather data is far coarser than that, so extra precision only gives away your exact address.
func roundCoordinate(name string) string {
	v := os.Getenv(name)
	if v == "" {
		return ""
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		log.Fatalf("%s must be a number, got %q", name, v)
	}
	rounded := strconv.FormatFloat(f, 'f', 2, 64)
	logSetting(name, rounded)
	return rounded
}

// today returns midnight UTC of the current UTC date.
func today() time.Time {
	return time.Now().UTC().Truncate(24 * time.Hour)
}

// Sets up all the required environment variables
func setRequiredEnvironmentVariables() {
	loadSecretsFile()

	glowUsername = getEnvVar("glowUsername")
	glowPassword = getEnvVar("glowPassword")
	influxDbToken = getEnvVar("influxDbToken")
	influxDbUrl = getEnvVar("influxDbUrl")
	influxDbOrg = getEnvVar("influxDbOrg")
	influxDbBucket = getEnvVar("influxDbBucket")

	defaultInterval, _ = strconv.Atoi(os.Getenv("defaultInterval"))
	if defaultInterval == 0 {
		defaultInterval = 30
	}
	if defaultInterval < 5 {
		defaultInterval = 5
	}

	// Weather (optional - enabled when latitude and longitude are both set)
	latitude = roundCoordinate("latitude")
	longitude = roundCoordinate("longitude")
	tz := getOptionalEnvVar("timezone", "Europe/London")
	loc, err := time.LoadLocation(tz)
	if err != nil {
		log.Fatalf("Invalid timezone %q: %v", tz, err)
	}
	localZone = loc

	// MQTT from a Glow display / CAD (optional - enabled when mqttBroker is set)
	mqttBroker = getOptionalEnvVar("mqttBroker", "")
	mqttUsername = getOptionalEnvVar("mqttUsername", "")
	mqttPassword = getOptionalEnvVar("mqttPassword", "")
	mqttTopicPrefix = getOptionalEnvVar("mqttTopicPrefix", "glow")
}

// backfillRangeFromEnv reads backfillDays or backfillFrom/backfillTo.
// ok is false when no backfill was requested, in which case the app runs normally.
func backfillRangeFromEnv() (from, to time.Time, ok bool) {
	to = today()

	if v := os.Getenv("backfillTo"); v != "" {
		t, err := time.Parse(dateFmt, v)
		if err != nil {
			log.Fatalf("backfillTo must be YYYY-MM-DD, got %q", v)
		}
		to = t
	}

	if v := os.Getenv("backfillFrom"); v != "" {
		t, err := time.Parse(dateFmt, v)
		if err != nil {
			log.Fatalf("backfillFrom must be YYYY-MM-DD, got %q", v)
		}
		from = t
	} else if v := os.Getenv("backfillDays"); v != "" {
		days, err := strconv.Atoi(v)
		if err != nil || days < 1 {
			log.Fatalf("backfillDays must be a whole number of 1 or more, got %q", v)
		}
		from = to.AddDate(0, 0, -days)
	} else {
		return time.Time{}, time.Time{}, false
	}

	if from.After(to) {
		log.Fatalf("Backfill start %s is after end %s", from.Format(dateFmt), to.Format(dateFmt))
	}
	return from, to, true
}
