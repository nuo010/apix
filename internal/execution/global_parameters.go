package execution

import (
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/vars"
)

// ExpandRequest shares dynamic values across defaults and the authored request.
func ExpandRequest(req model.Request, settings model.Settings, values []model.KV) model.Request {
	expander := vars.NewExpander(values)
	own := expander.Apply(req)
	if settings.GlobalParameters == nil || own.DisableGlobalParameters {
		return own
	}
	g := settings.GlobalParameters
	defaults := expander.Apply(model.Request{Params: g.Params, Headers: g.Headers, Body: g.Body})
	return model.ApplyGlobalParameters(own, &model.GlobalParameters{Params: defaults.Params, Headers: defaults.Headers, Body: defaults.Body})
}
