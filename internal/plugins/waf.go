package plugins

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/olhy-services/olhy-gateway/internal/plugin"
)

func init() {
	plugin.Register("waf", func(raw map[string]any, env *plugin.Env) (plugin.Instance, error) {
		p := &waf{
			base:         base{name: "waf", priority: 15},
			status:       plugin.Int(raw, "block_status", http.StatusForbidden),
			maxUserAgent: plugin.Int(raw, "max_user_agent", 512),
		}
		if p.status < 400 || p.status > 499 {
			return nil, errConfig("waf", "block_status must be a 4xx status code")
		}
		rules, ok := raw["rules"].([]any)
		if !ok {
			return nil, errConfig("waf", "rules must be a list")
		}
		for _, item := range rules {
			obj, ok := item.(map[string]any)
			if !ok {
				return nil, errConfig("waf", "each rule must be an object")
			}
			rule := wafRule{
				name:   plugin.String(obj, "name", "rule"),
				target: strings.ToLower(plugin.String(obj, "target", "path")),
				header: plugin.String(obj, "header", ""),
			}
			pattern := plugin.String(obj, "pattern", "")
			if pattern == "" {
				return nil, errConfig("waf", "rule "+rule.name+": pattern is required")
			}
			re, err := regexp.Compile(pattern)
			if err != nil {
				return nil, errConfig("waf", "rule "+rule.name+": invalid regex: "+err.Error())
			}
			rule.re = re
			switch rule.target {
			case "path", "query", "user_agent", "method":
			case "header":
				if rule.header == "" {
					return nil, errConfig("waf", "rule "+rule.name+": header target requires header")
				}
			default:
				return nil, errConfig("waf", "rule "+rule.name+": target must be path, query, header, user_agent or method")
			}
			p.rules = append(p.rules, rule)
		}
		return p, nil
	})
}

type wafRule struct {
	name   string
	target string
	header string
	re     *regexp.Regexp
}

type waf struct {
	base
	status       int
	maxUserAgent int
	rules        []wafRule
}

func (p *waf) OnRequest(ctx *plugin.Context) error {
	if p.maxUserAgent > 0 && len(ctx.R.UserAgent()) > p.maxUserAgent {
		ctx.AbortJSON(p.status, map[string]string{"message": "request blocked by security policy"})
		return nil
	}
	for _, rule := range p.rules {
		value := ""
		switch rule.target {
		case "path":
			value = ctx.R.URL.Path
		case "query":
			value = ctx.R.URL.RawQuery
		case "user_agent":
			value = ctx.R.UserAgent()
		case "method":
			value = ctx.R.Method
		case "header":
			value = ctx.R.Header.Get(rule.header)
		}
		if value != "" && rule.re.MatchString(value) {
			ctx.Vars["waf_rule"] = rule.name
			ctx.AbortJSON(p.status, map[string]string{"message": "request blocked by security policy"})
			return nil
		}
	}
	return nil
}
