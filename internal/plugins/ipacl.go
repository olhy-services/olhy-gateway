package plugins

import (
	"net"
	"net/http"

	"github.com/olhy-services/olhy-gateway/internal/plugin"
)

func init() {
	plugin.Register("ip-acl", func(raw map[string]any, env *plugin.Env) (plugin.Instance, error) {
		p := &ipACL{base: base{name: "ip-acl", priority: 20}}
		for _, cidr := range plugin.StringSlice(raw, "allow", nil) {
			n, err := parseCIDR(cidr)
			if err != nil {
				return nil, errConfig("ip-acl", "invalid allow entry "+cidr+": "+err.Error())
			}
			p.allow = append(p.allow, n)
		}
		for _, cidr := range plugin.StringSlice(raw, "deny", nil) {
			n, err := parseCIDR(cidr)
			if err != nil {
				return nil, errConfig("ip-acl", "invalid deny entry "+cidr+": "+err.Error())
			}
			p.deny = append(p.deny, n)
		}
		return p, nil
	})
}

type ipACL struct {
	base
	allow []*net.IPNet
	deny  []*net.IPNet
}

func (p *ipACL) OnRequest(ctx *plugin.Context) error {
	ip := net.ParseIP(ctx.ClientIP())
	if ip == nil {
		ctx.AbortJSON(http.StatusForbidden, map[string]string{"message": "forbidden"})
		return nil
	}
	for _, n := range p.deny {
		if n.Contains(ip) {
			ctx.AbortJSON(http.StatusForbidden, map[string]string{"message": "forbidden"})
			return nil
		}
	}
	if len(p.allow) == 0 {
		return nil
	}
	for _, n := range p.allow {
		if n.Contains(ip) {
			return nil
		}
	}
	ctx.AbortJSON(http.StatusForbidden, map[string]string{"message": "forbidden"})
	return nil
}

func parseCIDR(raw string) (*net.IPNet, error) {
	if ip := net.ParseIP(raw); ip != nil {
		bits := 128
		if ip.To4() != nil {
			bits = 32
			ip = ip.To4()
		}
		return &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)}, nil
	}
	_, n, err := net.ParseCIDR(raw)
	return n, err
}
