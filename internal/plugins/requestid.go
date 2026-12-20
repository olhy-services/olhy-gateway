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
	if !validRequestID(id) {
		id = randomID()
		ctx.R.Header.Set(p.header, id)
	}
	ctx.ID = id
	ctx.Vars["request_id"] = id
	return nil
}

// validRequestID accepts only short opaque tokens from clients so traces and
// logs cannot be poisoned with arbitrary long or control-rich values.
func validRequestID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '-', c == '_', c == '.', c == ':':
		default:
			return false
		}
	}
	return true
}

func (p *requestID) OnResponse(ctx *plugin.Context) error {
	ctx.ResponseHeader().Set(p.header, ctx.ID)
	return nil
}
