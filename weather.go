package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"time"

	"github.com/influxdata/influxdb-client-go/v2/api/write"
)

// Open-Meteo historical weather API: free for non-commercial use, no API key, data back to 1940.
const weatherUrl = "https://archive-api.open-meteo.com/v1/archive"

// UK standard base temperature for heating degree days.
const hddBaseTemp = 15.5

var lastWeatherUpdate time.Time

type openMeteoDaily struct {
	Daily struct {
		Time []string   `json:"time"`
		Mean []*float64 `json:"temperature_2m_mean"`
		Max  []*float64 `json:"temperature_2m_max"`
		Min  []*float64 `json:"temperature_2m_min"`
	} `json:"daily"`
}

func weatherEnabled() bool {
	return latitude != "" && longitude != ""
}

// fetchWeather writes daily mean/max/min temperature and heating degree days for from..to inclusive.
// Each day is stored at local midnight so it lines up with daily energy totals in Grafana.
func fetchWeather(from, to time.Time) error {
	q := url.Values{}
	q.Set("latitude", latitude)
	q.Set("longitude", longitude)
	q.Set("start_date", from.Format(dateFmt))
	q.Set("end_date", to.Format(dateFmt))
	q.Set("daily", "temperature_2m_mean,temperature_2m_max,temperature_2m_min")
	q.Set("timezone", localZone.String())

	resp, err := httpClient.Get(weatherUrl + "?" + q.Encode())
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Open-Meteo returned %d: %s", resp.StatusCode, string(body))
	}

	var w openMeteoDaily
	if err := json.Unmarshal(body, &w); err != nil {
		return fmt.Errorf("reading Open-Meteo response: %w", err)
	}

	var points []*write.Point
	for i, day := range w.Daily.Time {
		t, err := time.ParseInLocation(dateFmt, day, localZone)
		if err != nil {
			return fmt.Errorf("unexpected date %q from Open-Meteo", day)
		}
		fields := map[string]interface{}{}
		if i < len(w.Daily.Mean) && w.Daily.Mean[i] != nil {
			fields["temp_mean"] = *w.Daily.Mean[i]
			fields["hdd"] = math.Round(math.Max(0, hddBaseTemp-*w.Daily.Mean[i])*10) / 10
		}
		if i < len(w.Daily.Max) && w.Daily.Max[i] != nil {
			fields["temp_max"] = *w.Daily.Max[i]
		}
		if i < len(w.Daily.Min) && w.Daily.Min[i] != nil {
			fields["temp_min"] = *w.Daily.Min[i]
		}
		if len(fields) == 0 {
			continue
		}
		points = append(points, write.NewPoint("Weather", map[string]string{"source": "open-meteo"}, fields, t))
	}

	if err := writePoints(points); err != nil {
		return fmt.Errorf("writing to InfluxDB: %w", err)
	}
	fmt.Printf("Weather %s to %s: wrote %d days\n", from.Format(dateFmt), to.Format(dateFmt), len(points))
	return nil
}

// backfillWeather fetches weather a year at a time.
func backfillWeather(from, to time.Time) error {
	for start := from; !start.After(to); start = start.AddDate(1, 0, 0) {
		end := start.AddDate(1, 0, -1)
		if end.After(to) {
			end = to
		}
		if err := fetchWeather(start, end); err != nil {
			return err
		}
		time.Sleep(apiPause)
	}
	return nil
}

// updateRecentWeather refreshes the last week (up to yesterday) at most every 6 hours.
// Recent days are revised by Open-Meteo for a few days, so re-writing them keeps values accurate.
func updateRecentWeather() {
	if !weatherEnabled() || time.Since(lastWeatherUpdate) < 6*time.Hour {
		return
	}
	yesterday := today().AddDate(0, 0, -1)
	if err := fetchWeather(yesterday.AddDate(0, 0, -7), yesterday); err != nil {
		fmt.Println("ERROR: weather update failed:", err)
		return
	}
	lastWeatherUpdate = time.Now()
}
