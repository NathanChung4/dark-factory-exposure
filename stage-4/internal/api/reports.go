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
	query.Deployment = values.Get("deployment_id")
	day, refusal := asOf(state, values)
	if refusal != nil {
		return nil, refusal
	}
	query.AsOf = day
	if query.Known, refusal = known(state, values, day); refusal != nil {
		return nil, refusal
	}
	// Refusals of the query come before the deployment it names (D23).
	if values.Has("deployment_id") {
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

// asOf reads the day a read asks for, or nil when it asks for none.
func asOf(state *store.State, values url.Values) (*int64, *apiError) {
	if !values.Has("as_of") {
		return nil, nil
	}
	day, err := strconv.ParseUint(values.Get("as_of"), 10, 63)
	if err != nil || int64(day) < state.Since() || int64(day) > state.Day {
		return nil, invalid("as_of must be a day from " + strconv.FormatInt(state.Since(), 10) +
			" to " + strconv.FormatInt(state.Day, 10))
	}
	asked := int64(day)
	return &asked, nil
}

// known reads the day of knowledge a read of a past day asks for, or nil when
// it asks for none: a day from that one to the highest accepted day.
func known(state *store.State, values url.Values, asOf *int64) (*int64, *apiError) {
	if !values.Has("known") {
		return nil, nil
	}
	if asOf == nil {
		return nil, invalid("known needs as_of")
	}
	earliest := max(*asOf, state.Floor())
	day, err := strconv.ParseUint(values.Get("known"), 10, 63)
	if err != nil || int64(day) < earliest || int64(day) > state.Day {
		return nil, invalid("known must be a day from " + strconv.FormatInt(earliest, 10) +
			" to " + strconv.FormatInt(state.Day, 10))
	}
	asked := int64(day)
	return &asked, nil
}

func readSummary(state *store.State, _ store.Caller, r *http.Request, _ string) (any, *apiError) {
	values := r.URL.Query()
	day, refusal := asOf(state, values)
	if refusal != nil {
		return nil, refusal
	}
	knownDay, refusal := known(state, values, day)
	if refusal != nil {
		return nil, refusal
	}
	return state.Summary(day, knownDay), nil
}
