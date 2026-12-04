package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/influxdata/influxdb-client-go/v2/api/write"
)

var httpClient = &http.Client{Timeout: 30 * time.Second}
var tokenMu sync.Mutex

type meter struct {
	name       string
	resourceId string // consumption (kWh)
	costId     string // cost (pence); empty if the account doesn't have one
}

// meters returns the consumption resources this account has (gas is skipped if there isn't one).
func meters() []meter {
	var m []meter
	if electricityConsumptionId != "" {
		m = append(m, meter{"Electricity", electricityConsumptionId, electricityCostId})
	}
	if gasConsumptionId != "" {
		m = append(m, meter{"Gas", gasConsumptionId, gasCostId})
	}
	return m
}

// ensureToken returns a valid Glowmarkt token, logging in again if it's missing or expires within the hour.
func ensureToken() (string, error) {
	tokenMu.Lock()
	defer tokenMu.Unlock()

	if token != "" && time.Now().Add(time.Hour).Unix() < tokenExpiry {
		return token, nil
	}

	auth, err := getToken()
	if err != nil {
		return "", err
	}
	token = auth.Token
	tokenExpiry = auth.Exp
	fmt.Printf("Logged in to Glowmarkt, token expires %s\n", time.Unix(tokenExpiry, 0).UTC().Format(time.RFC3339))
	return token, nil
}

// getToken logs in to the Glowmarkt API.
func getToken() (authorisation, error) {
	var auth authorisation

	body, err := json.Marshal(authBody{Username: glowUsername, Password: glowPassword, ApplicationId: applicationId})
	if err != nil {
		return auth, err
	}

	req, err := http.NewRequest("POST", authUrl, bytes.NewBuffer(body))
	if err != nil {
		return auth, fmt.Errorf("creating auth request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")

	resp, err := httpClient.Do(req)
	if err != nil {
		return auth, fmt.Errorf("calling auth API: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return auth, fmt.Errorf("auth API returned %d: %s", resp.StatusCode, string(respBody))
	}
	if err := json.Unmarshal(respBody, &auth); err != nil {
		return auth, fmt.Errorf("reading auth response: %w", err)
	}
	if !auth.Valid || auth.Token == "" {
		return auth, fmt.Errorf("auth API did not return a valid token - check glowUsername/glowPassword")
	}
	return auth, nil
}

// glowGet performs an authenticated GET against the Glowmarkt API.
func glowGet(url string) (*http.Response, error) {
	tok, err := ensureToken()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Add("Content-Type", "application/json")
	req.Header.Add("applicationId", applicationId)
	req.Header.Add("token", tok)
	return httpClient.Do(req)
}

// Gets all the virtual Entity Id's and stores them in Variables
func getVirtualEntities() error {
	resp, err := glowGet(baseUrl + "virtualentity/")
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("virtualentity API returned %d: %s", resp.StatusCode, string(body))
	}

	var ves virtualEntities
	if err := json.Unmarshal(body, &ves); err != nil {
		return fmt.Errorf("reading virtualentity response: %w", err)
	}

	// Find the virtual entity that has resources
	for _, ve := range ves {
		if len(ve.Resources) == 0 {
			continue
		}
		for _, resource := range ve.Resources {
			switch resource.Name {
			case "gas consumption":
				gasConsumptionId = resource.ResourceID
			case "gas cost":
				gasCostId = resource.ResourceID
			case "electricity consumption":
				electricityConsumptionId = resource.ResourceID
			case "electricity cost":
				electricityCostId = resource.ResourceID
			}
		}
		break
	}

	fmt.Println("gasConsumptionId: ", gasConsumptionId)
	fmt.Println("gasCostId: ", gasCostId)
	fmt.Println("electricityConsumptionId: ", electricityConsumptionId)
	fmt.Println("electricityCostId: ", electricityCostId)

	if len(meters()) == 0 {
		return fmt.Errorf("no electricity or gas consumption resources found on this Glowmarkt account")
	}
	return nil
}

// sendCatchup asks Glowmarkt to pull the latest data from the meter, then waits for it to arrive.
func sendCatchup(resourceId string) {
	resp, err := glowGet(resourceUrl + resourceId + "/catchup")
	if err != nil {
		fmt.Println("Catchup request failed:", err)
		return
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		fmt.Println("Sent catchup")
	}
	time.Sleep(30 * time.Second)
}

// getBody GETs a Glowmarkt URL and returns the body of a 200 response.
// retryable is true for network errors/timeouts and 5xx responses.
func getBody(url string) (body []byte, retryable bool, err error) {
	resp, err := glowGet(url)
	if err != nil {
		return nil, true, err
	}
	defer resp.Body.Close()

	body, err = io.ReadAll(resp.Body)
	if err != nil {
		return nil, true, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode >= 500, fmt.Errorf("readings API returned %d: %s", resp.StatusCode, truncate(string(body), 300))
	}
	return body, false, nil
}

// fetchReadings gets half-hourly readings for a resource between from and to (UTC).
// Consumption resources return kWh; cost resources return pence.
func fetchReadings(resourceId string, from, to time.Time) (*veConsumptionData, error) {
	// Never ask for the future, and use nulls=1 so periods with no data yet come back
	// as null (skipped) rather than 0 (which would be written as a real reading).
	if now := time.Now().UTC(); to.After(now) {
		to = now
	}
	url := resourceUrl + resourceId + "/readings?period=PT30M&function=sum&nulls=1" +
		"&from=" + from.UTC().Format(glowTimeFmt) + "&to=" + to.UTC().Format(glowTimeFmt)

	// Glowmarkt occasionally takes longer than the timeout or returns a 5xx; retry those.
	const attempts = 3
	var body []byte
	for attempt := 1; ; attempt++ {
		var retryable bool
		var err error
		body, retryable, err = getBody(url)
		if err == nil {
			break
		}
		if !retryable || attempt == attempts {
			return nil, err
		}
		wait := time.Duration(attempt*10) * time.Second
		fmt.Printf("Retrying in %s (attempt %d of %d failed: %v)\n", wait, attempt, attempts, err)
		time.Sleep(wait)
	}

	var details veConsumptionData
	if err := json.Unmarshal(body, &details); err != nil {
		return nil, fmt.Errorf("reading readings response: %w", err)
	}
	return &details, nil
}

// getMeterReadings fetches half-hourly readings for one meter and writes them to InfluxDB:
// kWh into field "kwh" and, where the account has a cost resource, pence into field "cost_p"
// on the same points. Writing the same timestamps again overwrites them, so overlapping ranges are safe.
func getMeterReadings(m meter, from, to time.Time, catchup bool) error {
	if catchup {
		sendCatchup(m.resourceId)
	}

	usage, err := fetchReadings(m.resourceId, from, to)
	if err != nil {
		return err
	}

	totalKwh := 0.0
	points := make([]*write.Point, 0, len(usage.Data))
	haveUsage := make(map[int64]bool, len(usage.Data))
	for _, d := range usage.Data {
		if d.Missing {
			continue
		}
		totalKwh += d.Kwh
		haveUsage[d.Timestamp.Unix()] = true
		points = append(points, readingPoint(m.name, "kwh", d.Kwh, d.Timestamp))
	}
	if err := writePoints(points); err != nil {
		return fmt.Errorf("writing to InfluxDB: %w", err)
	}
	fmt.Printf("%s %s to %s: wrote %d readings, %.3f kWh total\n",
		m.name, from.UTC().Format(glowTimeFmt), to.UTC().Format(glowTimeFmt), len(points), totalKwh)

	// Cost is a nice-to-have: a failure here is logged but doesn't fail the chunk.
	if m.costId != "" && len(haveUsage) > 0 {
		if err := getCostReadings(m, from, to, haveUsage); err != nil {
			fmt.Printf("WARNING: %s cost readings unavailable for %s to %s: %v\n",
				m.name, from.UTC().Format(dateFmt), to.UTC().Format(dateFmt), err)
		}
	}
	return nil
}

// getCostReadings writes the half-hourly cost (pence, usage only) for one meter.
// The cost resource returns 0 rather than null when there's no usage data, so only
// periods that have a kWh reading (haveUsage, keyed by unix seconds) are written.
func getCostReadings(m meter, from, to time.Time, haveUsage map[int64]bool) error {
	cost, err := fetchReadings(m.costId, from, to)
	if err != nil {
		return err
	}
	if cost.Units != "" && cost.Units != "pence" {
		return fmt.Errorf("expected units of pence but got %q, not writing", cost.Units)
	}

	totalPence := 0.0
	points := make([]*write.Point, 0, len(cost.Data))
	for _, d := range cost.Data {
		if d.Missing || !haveUsage[d.Timestamp.Unix()] {
			continue
		}
		totalPence += d.Kwh // the value column; for a cost resource it's pence
		points = append(points, readingPoint(m.name, "cost_p", d.Kwh, d.Timestamp))
	}
	if err := writePoints(points); err != nil {
		return fmt.Errorf("writing to InfluxDB: %w", err)
	}
	fmt.Printf("%s cost: wrote %d readings, £%.2f total\n", m.name, len(points), totalPence/100)
	return nil
}

func readingPoint(meterName, field string, value float64, t time.Time) *write.Point {
	return write.NewPoint("Reading", map[string]string{"meter": meterName}, map[string]interface{}{field: value}, t)
}

// pullRecentReadings is the regular poll. It re-reads yesterday as well as today,
// so readings that reach Glowmarkt late (common with DCC data) still get picked up.
func pullRecentReadings() {
	from := today().AddDate(0, 0, -1)
	to := time.Now().UTC()

	for _, m := range meters() {
		if err := getMeterReadings(m, from, to, catchupRequired); err != nil {
			fmt.Printf("ERROR: %s poll failed: %v\n", m.name, err)
		}
	}

	updateTariffs()
	updateRecentWeather()
}
