# Contributing

Thanks for helping. Issues and pull requests are welcome.

## Before you start

- For a bug, open an issue with the bug report template, including your vLLM version and the metric names it exposes (`curl <vllm>:8000/metrics | grep vllm:`).
- For a larger change (new trigger, new metric, Helm chart), open a feature request first so we can agree on the approach.

## Local setup

```sh
go vet ./...
go test ./...
make build
```

To test without a GPU, run the mock server and the exporter as shown in the README quick start.

## Pull requests

- Keep each PR to one change.
- Run `gofmt -w ./cmd ./internal`, `go vet ./...` and `go test ./...` before pushing. CI runs the same checks.
- Add or update tests in `internal/metrics` when you change parsing or the pressure formula.
- If you change a manifest, say which cluster and KEDA/Prometheus versions you tested it on.

## License

By contributing, you agree that your contributions are licensed under the MIT License.
