package plugins

import (
	"github.com/olhy-services/olhy-gateway/internal/plugin"
)

func init() {
	plugin.Register("request-id", func(raw map[string]any, env *plugin.Env) (plugin.Instance, error) {
		return &requestID{
			base:   base{name: "request-id", priority: 1},
			header: plugin.String(raw, "header", "X-Request-Id"),
		}, nil
	})
}

type requestID struct {
	base
	header string
}

func (p *requestID) OnRequest(ctx *plugin.Context) error {
	id := ctx.R.Header.Get(p.header)
	if id == "" {
		id = randomID()
		ctx.R.Header.Set(p.header, id)
	}
	ctx.ID = id
	ctx.Vars["request_id"] = id
	return nil
}

func (p *requestID) OnResponse(ctx *plugin.Context) error {
	ctx.ResponseHeader().Set(p.header, ctx.ID)
	return nil
}
