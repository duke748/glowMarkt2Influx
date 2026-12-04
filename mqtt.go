package main

import (
	"encoding/json"
	"fmt"
	"math"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/influxdata/influxdb-client-go/v2/api/write"
)

// The Glow display reports this power value when it can't read the meter.
const glowPowerError = -8388.608

// One meter's section of a Glow display MQTT message
// (topics glow/<device id>/SENSOR/electricitymeter and .../gasmeter).
type glowMeterReading struct {
	Energy struct {
		Export struct {
			Cumulative *float64 `json:"cumulative"`
		} `json:"export"`
		Import struct {
			Cumulative    *float64 `json:"cumulative"`
			Day           *float64 `json:"day"`
			CumulativeVol *float64 `json:"cumulativevol"`
			Price         struct {
				UnitRate       *float64 `json:"unitrate"`
				StandingCharge *float64 `json:"standingcharge"`
			} `json:"price"`
		} `json:"import"`
	} `json:"energy"`
	Power struct {
		Value *float64 `json:"value"`
	} `json:"power"`
}

type glowSensorMessage struct {
	Electricity *glowMeterReading `json:"electricitymeter"`
	Gas         *glowMeterReading `json:"gasmeter"`
}

// startMqtt subscribes to the Glow display's local MQTT feed and writes each update to InfluxDB.
// It reconnects automatically if the broker restarts.
func startMqtt() {
	topic := mqttTopicPrefix + "/+/SENSOR/+"

	opts := mqtt.NewClientOptions().
		AddBroker(mqttBroker).
		SetClientID(fmt.Sprintf("glowmarkt2influx-%d", time.Now().Unix())).
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetConnectRetryInterval(30 * time.Second).
		SetOrderMatters(false) // handle messages in their own goroutines so InfluxDB writes don't block the connection
	if mqttUsername != "" {
		opts.SetUsername(mqttUsername)
		opts.SetPassword(mqttPassword)
	}

	opts.SetOnConnectHandler(func(c mqtt.Client) {
		fmt.Printf("MQTT connected to %s, subscribing to %s\n", mqttBroker, topic)
		if t := c.Subscribe(topic, 0, handleGlowMessage); t.Wait() && t.Error() != nil {
			fmt.Println("ERROR: MQTT subscribe failed:", t.Error())
		}
	})
	opts.SetConnectionLostHandler(func(_ mqtt.Client, err error) {
		fmt.Println("MQTT connection lost, will reconnect:", err)
	})

	// With ConnectRetry the client keeps trying in the background, so don't wait on the token.
	mqtt.NewClient(opts).Connect()
}

func handleGlowMessage(_ mqtt.Client, msg mqtt.Message) {
	var m glowSensorMessage
	if err := json.Unmarshal(msg.Payload(), &m); err != nil {
		fmt.Printf("ERROR: can't parse MQTT message on %s: %v\n", msg.Topic(), err)
		return
	}

	// Use the time we received it: the payload timestamp is when the meter was last read,
	// which can repeat across several power updates and would overwrite them.
	now := time.Now()

	var points []*write.Point
	if m.Electricity != nil {
		if p := livePoint("Electricity", m.Electricity, now, true); p != nil {
			points = append(points, p)
		}
	}
	if m.Gas != nil {
		// Gas power isn't reported by current Glow firmware, so it's skipped.
		if p := livePoint("Gas", m.Gas, now, false); p != nil {
			points = append(points, p)
		}
	}

	if err := writePoints(points); err != nil {
		fmt.Println("ERROR: writing MQTT reading to InfluxDB:", err)
	}
}

func livePoint(meterName string, r *glowMeterReading, t time.Time, includePower bool) *write.Point {
	fields := map[string]interface{}{}

	// The display sends 0 for values it doesn't know yet, so skip zeros on cumulative totals and prices.
	addIfPositive := func(name string, v *float64) {
		if v != nil && *v > 0 {
			fields[name] = *v
		}
	}
	addIfPositive("import_cumulative_kwh", r.Energy.Import.Cumulative)
	addIfPositive("export_cumulative_kwh", r.Energy.Export.Cumulative)
	addIfPositive("import_cumulative_m3", r.Energy.Import.CumulativeVol)
	// The display reports prices in pounds; store pence to match the Reading and Tariff measurements.
	addIfPositive("unit_rate_p", toPence(r.Energy.Import.Price.UnitRate))
	addIfPositive("standing_charge_p", toPence(r.Energy.Import.Price.StandingCharge))

	if r.Energy.Import.Day != nil {
		fields["import_day_kwh"] = *r.Energy.Import.Day
	}
	if includePower && r.Power.Value != nil && *r.Power.Value != glowPowerError {
		fields["power_w"] = *r.Power.Value * 1000
	}

	if len(fields) == 0 {
		return nil
	}
	return write.NewPoint("Live", map[string]string{"meter": meterName}, fields, t)
}

func toPence(pounds *float64) *float64 {
	if pounds == nil {
		return nil
	}
	p := math.Round(*pounds*100*10000) / 10000
	return &p
}
