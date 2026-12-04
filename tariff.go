package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/influxdata/influxdb-client-go/v2/api/write"
)

// Glowmarkt only exposes the *current* tariff, so recording it daily builds up
// a history of unit rates and standing charges from now on.

var lastTariffUpdate time.Time

// flexFloat accepts a JSON number or a numeric string.
type flexFloat float64

func (f *flexFloat) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	*f = flexFloat(v)
	return nil
}

type tariffResponse struct {
	Data []struct {
		CurrentRates struct {
			Rate           *flexFloat `json:"rate"`
			StandingCharge *flexFloat `json:"standingCharge"`
		} `json:"currentRates"`
	} `json:"data"`
}

// updateTariffs records each meter's current unit rate (p/kWh) and standing charge (p/day),
// at most every 6 hours. Each value is stored at local midnight, so there's one point per day.
func updateTariffs() {
	if time.Since(lastTariffUpdate) < 6*time.Hour {
		return
	}
	ok := true
	for _, m := range meters() {
		if err := fetchTariff(m); err != nil {
			fmt.Printf("WARNING: %s tariff unavailable: %v\n", m.name, err)
			ok = false
		}
	}
	if ok {
		lastTariffUpdate = time.Now()
	}
}

func fetchTariff(m meter) error {
	resp, err := glowGet(resourceUrl + m.resourceId + "/tariff")
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("tariff API returned %d: %s", resp.StatusCode, truncate(string(body), 300))
	}

	var t tariffResponse
	if err := json.Unmarshal(body, &t); err != nil {
		return fmt.Errorf("unexpected tariff response (%v): %s", err, truncate(string(body), 300))
	}

	fields := map[string]interface{}{}
	for _, d := range t.Data {
		if d.CurrentRates.Rate != nil {
			fields["unit_rate_p"] = float64(*d.CurrentRates.Rate)
		}
		if d.CurrentRates.StandingCharge != nil {
			fields["standing_charge_p"] = float64(*d.CurrentRates.StandingCharge)
		}
	}
	if len(fields) == 0 {
		return fmt.Errorf("no rates in tariff response: %s", truncate(string(body), 300))
	}

	y, mo, d := time.Now().In(localZone).Date()
	day := time.Date(y, mo, d, 0, 0, 0, 0, localZone)
	if err := writePoints([]*write.Point{write.NewPoint("Tariff", map[string]string{"meter": m.name}, fields, day)}); err != nil {
		return fmt.Errorf("writing to InfluxDB: %w", err)
	}
	fmt.Printf("%s tariff: %v\n", m.name, fields)
	return nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
