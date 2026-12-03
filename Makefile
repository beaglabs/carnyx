# The OpenTelemetry Collector needs Go >= 1.26; go.mod declares it, so an older
# go command fetches a suitable toolchain automatically.
OCB_VERSION := v0.166.0

.PHONY: test vet dist sim smoke demo bench vectors

test:
	go test -race ./...

vet:
	go vet ./...

dist:
	go run go.opentelemetry.io/collector/cmd/builder@$(OCB_VERSION) --config distribution/builder-config.yaml

sim:
	go run ./cmd/vita49sim $(ARGS)

smoke:
	./scripts/smoke.sh

demo:
	./scripts/demo.sh

bench:
	./bench/run.sh

vectors:
	go run testdata/vectors/vita49/gen.go
	go test ./receiver/... -run TestVectors -update
