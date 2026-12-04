package main

import (
	"fmt"
	"sync/atomic"
	"time"
)

// Glowmarkt limits how much half-hourly data one request can return, so ask for a week at a time.
const backfillChunkDays = 7

// Pause between API calls so a long backfill doesn't hammer Glowmarkt or Open-Meteo.
const apiPause = 2 * time.Second

var backfillRunning atomic.Bool

// runBackfill writes half-hourly readings, and daily weather if configured, for every day
// from `from` to `to` inclusive (both UTC midnight). It returns a description of each failed chunk.
func runBackfill(from, to time.Time) []string {
	fmt.Printf("Backfill starting: %s to %s\n", from.Format(dateFmt), to.Format(dateFmt))
	var failures []string

	end := to.AddDate(0, 0, 1) // exclusive end
	for start := from; start.Before(end); start = start.AddDate(0, 0, backfillChunkDays) {
		chunkEnd := start.AddDate(0, 0, backfillChunkDays)
		if chunkEnd.After(end) {
			chunkEnd = end
		}
		for _, m := range meters() {
			if err := getMeterReadings(m, start, chunkEnd.Add(-time.Second), false); err != nil {
				msg := fmt.Sprintf("%s %s to %s: %v", m.name, start.Format(dateFmt), chunkEnd.AddDate(0, 0, -1).Format(dateFmt), err)
				fmt.Println("ERROR:", msg)
				failures = append(failures, msg)
			}
			time.Sleep(apiPause)
		}
	}

	if weatherEnabled() {
		// Today's weather isn't complete yet, so stop at yesterday; the regular poll keeps it up to date.
		weatherTo := to
		if yesterday := today().AddDate(0, 0, -1); weatherTo.After(yesterday) {
			weatherTo = yesterday
		}
		if !from.After(weatherTo) {
			if err := backfillWeather(from, weatherTo); err != nil {
				msg := fmt.Sprintf("Weather %s to %s: %v", from.Format(dateFmt), weatherTo.Format(dateFmt), err)
				fmt.Println("ERROR:", msg)
				failures = append(failures, msg)
			}
		}
	}

	if len(failures) == 0 {
		fmt.Printf("Backfill finished: %s to %s, no errors\n", from.Format(dateFmt), to.Format(dateFmt))
	} else {
		fmt.Printf("Backfill finished with %d failed chunk(s) - re-run these ranges:\n", len(failures))
		for _, f := range failures {
			fmt.Println("  ", f)
		}
	}
	return failures
}
