package main

import (
	"encoding/json"
	"fmt"
	"time"
)

type authBody struct {
	Username      string `json:"username"`
	Password      string `json:"password"`
	ApplicationId string `json:"applicationId"`
}

type authorisation struct {
	Valid bool   `json:"valid"`
	Token string `json:"token"`
	Exp   int64  `json:"exp"`
	// UserGroups              []interface{} `json:"userGroups"`
	// FunctionalGroupAccounts []interface{} `json:"functionalGroupAccounts"`
	// AccountID               string        `json:"accountId"`
	// IsTempAuth              bool          `json:"isTempAuth"`
	Name string `json:"name"`
}

// One reading from the API, sent as a [unix seconds, value] pair.
// Value is kWh for consumption resources and pence for cost resources.
type vEConsumptionDataSlice struct {
	Timestamp time.Time
	Kwh       float64
	Missing   bool // the API sent null for this period
}

func (r *vEConsumptionDataSlice) UnmarshalJSON(b []byte) error {
	var vals []*float64
	if err := json.Unmarshal(b, &vals); err != nil {
		return err
	}
	if len(vals) != 2 || vals[0] == nil {
		return fmt.Errorf("expected [timestamp, value] but got %s", string(b))
	}

	r.Timestamp = time.Unix(int64(*vals[0]), 0)
	if vals[1] == nil {
		r.Missing = true
	} else {
		r.Kwh = *vals[1]
	}
	return nil
}

type veConsumptionData struct {
	Classifier string `json:"classifier"`
	// Data       [][]float64 `json:"data"`
	// Data []struct {
	// 	Timestamp time.Time
	// 	Kwh       float64
	// } `json:"data"`
	Data  []vEConsumptionDataSlice `json:"data"`
	Name  string                   `json:"name"`
	Query struct {
		From     string `json:"from"`
		Function string `json:"function"`
		Period   string `json:"period"`
		To       string `json:"to"`
	} `json:"query"`
	ResourceID     string `json:"resourceId"`
	ResourceTypeID string `json:"resourceTypeId"`
	Status         string `json:"status"`
	Units          string `json:"units"`
}

type virtualEntities []struct {
	// Clone         bool   `json:"clone"`
	// Active        bool   `json:"active"`
	// ApplicationID string `json:"applicationId"`
	// VeTypeID      string `json:"veTypeId"`
	// PostalCode    string `json:"postalCode"`
	Resources []struct {
		ResourceID     string `json:"resourceId"`
		ResourceTypeID string `json:"resourceTypeId"`
		Name           string `json:"name"`
	} `json:"resources"`
	// OwnerID    string        `json:"ownerId"`
	// Name       string        `json:"name"`
	// VeChildren []interface{} `json:"veChildren"`
	// VeID       string        `json:"veId"`
	// UpdatedAt  time.Time     `json:"updatedAt"`
	// CreatedAt  time.Time     `json:"createdAt"`
}
