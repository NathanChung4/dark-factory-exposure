package api

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"exposure/internal/store"
	"exposure/internal/version"
)

const (
	defaultLimit = 100
	maxLimit     = 500
)

type exposuresResponse struct {
	Exposures []store.Exposure `json:"exposures"`
	HasMore   bool             `json:"has_more"`
}

func readExposures(state *store.State, caller store.Caller, r *http.Request, _ string) (any, *apiError) {
	values := r.URL.Query()
	query, refusal := pageQuery(values)
	if refusal != nil {
		return nil, refusal
	}
	if caller.Role == store.Team {
		query.Team = caller.Team
	}
	if values.Has("deployment_id") {
		query.Deployment = values.Get("deployment_id")
		if refusal := visible(state, caller, query.Deployment); refusal != nil {
			return nil, refusal
		}
	}
	page, more := state.Exposures(query)
	return exposuresResponse{page, more}, nil
}

// pageQuery reads limit and after.
func pageQuery(values url.Values) (store.ExposureQuery, *apiError) {
	query := store.ExposureQuery{Limit: defaultLimit}
	if values.Has("limit") {
		text := values.Get("limit")
		limit, err := strconv.Atoi(text)
		if err != nil || !integerForm.MatchString(text) || limit < 1 || limit > maxLimit {
			return query, invalid("limit must be an integer from 1 to 500")
		}
		query.Limit = limit
	}
	if values.Has("ecosystem") {
		if _, err := version.ParseEcosystem(values.Get("ecosystem")); err != nil {
			return query, invalid("ecosystem must be plain, wren, heron or crane")
		}
		query.Ecosystem = values.Get("ecosystem")
	}
	if values.Has("after") {
		deployment, advisory, _ := strings.Cut(values.Get("after"), "/")
		if !identifier.MatchString(deployment) || !identifier.MatchString(advisory) {
			return query, invalid("after must be <deployment_id>/<advisory_id>")
		}
		query.AfterDeployment, query.AfterAdvisory = deployment, advisory
	}
	return query, nil
}

func readSummary(state *store.State, _ store.Caller, _ *http.Request, _ string) (any, *apiError) {
	return state.Summary(), nil
}
