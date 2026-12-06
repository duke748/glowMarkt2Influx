# go-glowMarkt
## Reads electricity/gas usage data from glowMarkt API from your SMETS1 or SMETS2 and injects into influxDB

![The included Grafana dashboard: live power, today's usage and cost, change against last year, and daily and half-hourly electricity and gas compared with the same dates last year](grafana/sample.png)

*The included [Grafana dashboard](#grafana-dashboard).*

For real-time data you need Glowmarkt compatible hardware - which works with either smart or traditional meters. People with SMETS2 (or E&A SMETS 1) meters can access their half hourly data via Bright for free.
Sign up using one of the links below and this will give you access to the API which is used to inject into influxDb

Optionally it can also:
- **backfill** historical half-hourly readings in one run
- store **daily temperatures** for your area (from [Open-Meteo](https://open-meteo.com/), free, no API key) so you can compare usage against the weather
- record **live readings** from a Glow display / CAD over its local **MQTT** feed

## Android App
https://play.google.com/store/apps/details?id=uk.co.hildebrand.brightionic&hl=en_GB&gl=US

## IOS App
https://apps.apple.com/gb/app/bright/id1369989022

## Settings

Settings are environment variables. Instead of setting them on the container, you can also put them in a **settings file** (see [secrets-glowmarkt.env.example](secrets-glowmarkt.env.example)) with one `KEY=value` per line. The app reads `/config/secrets-glowmarkt.env` if it exists, or the path in `secretsFile`. Variables set directly on the container take priority over the file.

### Required
| Variable | Description |
|---|---|
| `glowUsername` | Your Glowmarkt/Bright app username |
| `glowPassword` | Your Glowmarkt/Bright app password |
| `influxDbUrl` | Full URL of your InfluxDB instance, e.g. `http://192.168.1.20:8086` |
| `influxDbToken` | InfluxDB API token with write access to the bucket |
| `influxDbOrg` | InfluxDB organisation name |
| `influxDbBucket` | InfluxDB bucket to write to |

### Optional
| Variable | Default | Description |
|---|---|---|
| `defaultInterval` | `30` | Minutes between polls of the Glowmarkt API (minimum 5). Each poll re-reads yesterday and today, so readings that arrive late are still picked up. |
| `PORT` | `8080` | Port for the HTTP endpoints below |
| `latitude`, `longitude` | | Set both to record daily temperatures for that location, e.g. `51.48` and `-3.18`. Two decimal places is plenty. |
| `timezone` | `Europe/London` | Timezone used for daily weather values |
| `mqttBroker` | | Set to record live readings from a Glow display, e.g. `tcp://192.168.1.10:1883` |
| `mqttUsername`, `mqttPassword` | | MQTT broker login, if it needs one |
| `mqttTopicPrefix` | `glow` | Topic prefix the display publishes under (it subscribes to `<prefix>/+/SENSOR/+`) |
| `backfillDays` | | Run a one-off backfill of the previous N days plus today, then exit (see below) |
| `backfillFrom`, `backfillTo` | | Run a one-off backfill between these dates (`YYYY-MM-DD`, inclusive; `backfillTo` defaults to today), then exit |
| `secretsFile` | `/config/secrets-glowmarkt.env` | Settings file to read (see above) |

## Data written to InfluxDB

| Measurement | Tags | Fields | Notes |
|---|---|---|---|
| `Reading` | `meter` = `Electricity` / `Gas` | `kwh`, `cost_p` | kWh used, and its cost in pence, for each half hour. Timestamped at the start of the half hour. Cost comes from Glowmarkt's cost resource and excludes standing charges. It's written only if your account has one. |
| `Tariff` | `meter` = `Electricity` / `Gas` | `unit_rate_p` (p/kWh), `standing_charge_p` (p/day) | Current tariff, recorded once a day at local midnight. Glowmarkt only exposes the current tariff, so this history starts when you first run this version. |
| `Weather` | `source` = `open-meteo` | `temp_mean`, `temp_max`, `temp_min` (°C), `hdd` | One point per day at local midnight. `hdd` is heating degree days (base 15.5°C), useful for comparing gas usage between colder and milder periods |
| `Live` | `meter` = `Electricity` / `Gas` | `power_w`, `import_day_kwh`, `import_cumulative_kwh`, `export_cumulative_kwh`, `import_cumulative_m3`, `unit_rate_p`, `standing_charge_p` | From MQTT, timestamped when received. Electricity updates roughly every 10 seconds, gas less often. Fields only appear when the display reports them. |

Writing the same timestamp again overwrites the old value, so re-running a backfill over a range you already have is safe.

## Backfilling history

Set `backfillDays` **or** `backfillFrom` (and optionally `backfillTo`). The app fetches that range a week at a time, writes it, and **exits** without starting the poller. It pauses briefly between API calls. At the end it lists any ranges that failed, so you can re-run just those. If weather is configured, it backfills the weather for the same dates.

How far back you can go depends on how much history Glowmarkt holds for your meter. Try a small range first and check the data before asking for years.

```
docker run --rm -v glowmarkt-config:/config:ro \
  -e backfillFrom="2024-01-01" \
  ghcr.io/duke748/glowmarkt2influx:latest
```

Or, from a checkout of this repo with Go installed and the settings in your environment: `backfillDays=7 go run .`

You can also start a backfill on the running container. It returns straight away; follow progress in the container logs:

```
POST http://<yourcontainer>:8080/metrics
{
    "numberOfDays": 400
}
```

## Catchup

Asks Glowmarkt to pull fresh data from the meter before each poll (adds about 30 seconds per meter):

```
GET  http://<yourcontainer>:8080/catchup    ~ Gets the current catchup status
POST http://<yourcontainer>:8080/catchup    ~ Body: { "setCatchup": true }
```

## Live readings from a Glow display (MQTT)

In the Glow display's settings, point its MQTT output at your broker. If you use Home Assistant's Mosquitto broker, use that. Then set `mqttBroker` (plus `mqttUsername`/`mqttPassword` if needed) on this container. It subscribes alongside Home Assistant without affecting it, and writes to the `Live` measurement. That gives you near real-time power use in the same bucket as the half-hourly history.

## Docker image

GitHub Actions ([.github/workflows/docker.yml](.github/workflows/docker.yml)) builds the image for Intel/AMD and ARM on every push to `main`. It publishes the image as `ghcr.io/duke748/glowmarkt2influx:latest`, so you don't need to build anything yourself.

To build it locally instead, run `docker build --tag goglowmarkt .`.

## Running on a QNAP (Container Station)

1. **Settings file:** in Container Station, create a volume, for example `glowmarkt-config`. Fill in a copy of [secrets-glowmarkt.env.example](secrets-glowmarkt.env.example), name it `secrets-glowmarkt.env`, and copy it into the volume's folder. Container Station shows that folder as the volume's mountpoint; it looks something like `/share/<pool>/<container-data>/volumes/glowmarkt-config/_data/`. If File Station doesn't show it, copy the file over SSH: `scp secrets-glowmarkt.env <user>@<qnap-ip>:<mountpoint>/`.
2. **Container:** in Container Station, go to **Applications → Create**. Name it `glowmarkt`, paste in [docker-compose.yml](docker-compose.yml) (change `glowmarkt-config` if you named your volume differently), and click **Create**. Container Station pulls the image and starts it. It runs from then on and restarts automatically after a reboot.
3. **Check:** open the container's logs. You should see `Loaded N settings from /config/secrets-glowmarkt.env`, then `InfluxDB health: pass`, then readings being written.

**To update:** after new code is pushed, recreate the application in Container Station so it pulls the new `latest` image. If you change `secrets-glowmarkt.env`, restart the container.

Without Container Station, the same thing with plain Docker is:

```
docker run -d --name glowmarkt --restart unless-stopped -p 8080:8080 \
  -v glowmarkt-config:/config:ro \
  ghcr.io/duke748/glowmarkt2influx:latest
```

## Grafana dashboard

[grafana/glowmarkt-dashboard.json](grafana/glowmarkt-dashboard.json) is a ready-made dashboard for InfluxDB 2.x with Flux queries. To import it, open **Dashboards → New → Import** and upload the file. Then pick your InfluxDB data source and bucket from the dropdowns at the top.

The dashboard has these sections:
- **Today**: live power, kWh and usage cost so far today, and % change against the same dates last year for the selected range.
- **Electricity and Gas**: daily bars with last year as a grey line, half-hourly detail, live power, and gas per heating degree day. The degree-day panel compares heating efficiency with the weather taken into account.
- **Weather**: daily mean temperature, this year against last year.
- **Month by month**: monthly totals, this year against last year.
- **Prices**: the price you actually paid per kWh (worked out from Glowmarkt's cost history), daily cost, current tariff, and standing charge history.

Panels for data you haven't set up (MQTT, weather) show "No data". The queries assume the `Europe/London` timezone for daily totals.

### About price history

Glowmarkt's tariff endpoint returns only the **current** unit rate and standing charge. Its cost resources do have history: each half hour's usage cost in pence, worked out from the tariff your supplier reported through the meter. Dividing that cost by kWh gives the unit rate you were actually charged on each past day. The backfill fetches it for you. One exception: for periods before Glowmarkt's tariff records begin, it seems to use your *current* rate. In testing, the first three weeks of history all came out at exactly today's unit rate before switching to the real historical rate. Treat the first few weeks of price history with suspicion. Standing charges have no history in Glowmarkt, so they're recorded daily from when you start running this version. The tariff comes from your supplier through the meter and is occasionally wrong, so compare it with a bill.

## Writing your own Flux queries: comparing with last year

Replace `glow` with your bucket name. Set the dashboard time range to, say, the last 30 days.

**Daily electricity, this year vs last year** (put both queries in one panel):

```flux
import "timezone"
option location = timezone.location(name: "Europe/London")

from(bucket: "glow")
  |> range(start: v.timeRangeStart, stop: v.timeRangeStop)
  |> filter(fn: (r) => r._measurement == "Reading" and r._field == "kwh" and r.meter == "Electricity")
  |> aggregateWindow(every: 1d, fn: sum, timeSrc: "_start", createEmpty: false)
  |> keep(columns: ["_time", "_value"])
  |> rename(columns: {_value: "This year"})
```

```flux
import "date"
import "timezone"
option location = timezone.location(name: "Europe/London")

from(bucket: "glow")
  |> range(start: date.sub(d: 1y, from: v.timeRangeStart), stop: date.sub(d: 1y, from: v.timeRangeStop))
  |> filter(fn: (r) => r._measurement == "Reading" and r._field == "kwh" and r.meter == "Electricity")
  |> aggregateWindow(every: 1d, fn: sum, timeSrc: "_start", createEmpty: false)
  |> timeShift(duration: 1y)
  |> keep(columns: ["_time", "_value"])
  |> rename(columns: {_value: "Last year"})
```

- To compare **today with the same day last year** half hour by half hour, set the time range to "Today" and remove the `aggregateWindow` lines.
- `1y` lines up calendar dates. To line up **weekdays** instead (this Monday vs the Monday a year ago), use `52w` in both places.
- Use `r.meter == "Gas"` for gas.

**Temperature on the same panel** (put it on a right-hand axis with a Grafana field override). Swap `1y` in for last year's temperature the same way as above:

```flux
from(bucket: "glow")
  |> range(start: v.timeRangeStart, stop: v.timeRangeStop)
  |> filter(fn: (r) => r._measurement == "Weather" and r._field == "temp_mean")
  |> keep(columns: ["_time", "_value"])
  |> rename(columns: {_value: "Mean temp °C"})
```

**Gas per heating degree day** (shows whether you're using more gas than last year once the weather is taken into account):

```flux
import "timezone"
option location = timezone.location(name: "Europe/London")

gas = from(bucket: "glow")
  |> range(start: v.timeRangeStart, stop: v.timeRangeStop)
  |> filter(fn: (r) => r._measurement == "Reading" and r._field == "kwh" and r.meter == "Gas")
  |> aggregateWindow(every: 1d, fn: sum, timeSrc: "_start", createEmpty: false)
  |> keep(columns: ["_time", "_value"])

hdd = from(bucket: "glow")
  |> range(start: v.timeRangeStart, stop: v.timeRangeStop)
  |> filter(fn: (r) => r._measurement == "Weather" and r._field == "hdd")
  |> keep(columns: ["_time", "_value"])

join(tables: {gas: gas, hdd: hdd}, on: ["_time"])
  |> filter(fn: (r) => r._value_hdd > 0.5)
  |> map(fn: (r) => ({_time: r._time, "kWh per degree day": r._value_gas / r._value_hdd}))
```
