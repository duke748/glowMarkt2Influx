package main

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
)

type returnMetricsStruct struct {
	NumberOfDays int `json:"numberOfDays"`
}

// returnMetricsData starts a backfill of the previous numberOfDays days plus today.
// It returns straight away; progress is in the container logs.
func returnMetricsData(c *gin.Context) {
	body := returnMetricsStruct{}
	if err := c.BindJSON(&body); err != nil {
		c.AbortWithError(http.StatusBadRequest, err)
		return
	}
	if body.NumberOfDays < 1 {
		c.JSON(http.StatusBadRequest, gin.H{"message": "numberOfDays must be 1 or more"})
		return
	}
	if !backfillRunning.CompareAndSwap(false, true) {
		c.JSON(http.StatusConflict, gin.H{"message": "A backfill is already running"})
		return
	}

	to := today()
	from := to.AddDate(0, 0, -body.NumberOfDays)
	go func() {
		defer backfillRunning.Store(false)
		runBackfill(from, to)
	}()

	c.JSON(http.StatusAccepted, gin.H{"message": fmt.Sprintf(
		"Accepted. Backfilling %s to %s - watch the logs for progress", from.Format(dateFmt), to.Format(dateFmt))})
}
