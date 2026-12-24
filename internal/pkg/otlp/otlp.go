// Package otlp 提供日志和追踪共用的 OTLP/HTTP 配置。
package otlp

import (
	"errors"
	"net/url"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/resource"
)

func Endpoint(raw, defaultPath string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("invalid OTLP endpoint")
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = defaultPath
	}
	return u.String(), nil
}

func Resource() *resource.Resource {
	return resource.NewSchemaless(attribute.String("service.name", "ai-gateway"))
}
