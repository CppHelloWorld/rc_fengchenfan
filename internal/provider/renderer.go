package provider

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"text/template"

	"github.com/CppHelloWorld/rc_fengchenfan/internal/notification"
)

type RenderedRequest struct {
	Method  string
	URL     string
	Headers map[string]string
	Body    []byte
	Timeout int
}

type TemplateContext struct {
	Job         *notification.Job
	Provider    Config
	DeliveryKey string
}

func Render(cfg Config, job *notification.Job) (RenderedRequest, error) {
	ctx := TemplateContext{Job: job, Provider: cfg, DeliveryKey: job.DeliveryKey}

	renderedURL, err := renderTemplate("url", cfg.URL, ctx)
	if err != nil {
		return RenderedRequest{}, err
	}
	if _, err := url.ParseRequestURI(renderedURL); err != nil {
		return RenderedRequest{}, fmt.Errorf("invalid provider url: %w", err)
	}

	body, err := renderTemplate("body", cfg.BodyTemplate, ctx)
	if err != nil {
		return RenderedRequest{}, err
	}

	headers := make(map[string]string, len(cfg.Headers)+1)
	for key, value := range cfg.Headers {
		renderedValue, err := renderTemplate("header_"+key, value, ctx)
		if err != nil {
			return RenderedRequest{}, err
		}
		headers[key] = renderedValue
	}
	if _, ok := headers["Content-Type"]; !ok {
		headers["Content-Type"] = "application/json"
	}
	if cfg.Idempotency.Enabled {
		headers[cfg.Idempotency.Header] = job.DeliveryKey
	}

	return RenderedRequest{
		Method:  strings.ToUpper(cfg.Method),
		URL:     renderedURL,
		Headers: headers,
		Body:    []byte(body),
		Timeout: cfg.TimeoutMillis,
	}, nil
}

func RenderIdempotencyQuery(cfg Config, job *notification.Job) (RenderedRequest, error) {
	if !cfg.HasIdempotencyQuery() {
		return RenderedRequest{}, fmt.Errorf("provider %q does not support idempotency query", cfg.Name)
	}
	ctx := TemplateContext{Job: job, Provider: cfg, DeliveryKey: job.DeliveryKey}

	renderedURL, err := renderTemplate("idempotency_query_url", cfg.Idempotency.QueryURL, ctx)
	if err != nil {
		return RenderedRequest{}, err
	}
	if _, err := url.ParseRequestURI(renderedURL); err != nil {
		return RenderedRequest{}, fmt.Errorf("invalid idempotency query url: %w", err)
	}

	method := cfg.Idempotency.QueryMethod
	if method == "" {
		method = "GET"
	}
	headers := map[string]string{}
	if cfg.Idempotency.Header != "" {
		headers[cfg.Idempotency.Header] = job.DeliveryKey
	}
	return RenderedRequest{
		Method:  strings.ToUpper(method),
		URL:     renderedURL,
		Headers: headers,
		Timeout: cfg.TimeoutMillis,
	}, nil
}

func NewHTTPRequest(req RenderedRequest) (*http.Request, error) {
	httpReq, err := http.NewRequest(req.Method, req.URL, bytes.NewReader(req.Body))
	if err != nil {
		return nil, err
	}
	for key, value := range req.Headers {
		httpReq.Header.Set(key, value)
	}
	return httpReq, nil
}

func renderTemplate(name, source string, data TemplateContext) (string, error) {
	tmpl, err := template.New(name).Funcs(template.FuncMap{
		"toJSON": func(v any) (string, error) {
			data, err := json.Marshal(v)
			if err != nil {
				return "", err
			}
			return string(data), nil
		},
	}).Option("missingkey=error").Parse(source)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}
