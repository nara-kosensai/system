// Package api は api/openapi.yaml から生成したサーバーのインターフェースと型を持つ（01-FR-05）。
package api

//go:generate go run ../../cmd/openapi-check ../../api/openapi.yaml
//go:generate go tool oapi-codegen -config ../../api/oapi-codegen.yaml ../../api/openapi.yaml
