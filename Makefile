.PHONY: test lint demo logs

RUN = go run ./plugin/scripts
LOGS = examples/logs
BIN = $(CURDIR)/.bin

test:
	test -z "$$(gofmt -l plugin tests examples)"
	go vet ./...
	cd examples/programs && go vet ./... && go vet -tags v2 ./...
	go test -race ./...

lint:
	claude plugin validate ./plugin --strict
	claude plugin validate . --strict

demo:
	$(RUN) $(LOGS)/orders-v1.log
	$(RUN) -base $(LOGS)/orders-v1.log $(LOGS)/orders-v2.log
	$(RUN) $(LOGS)/healthy.log

# Rebuilds the example logs from the programs in examples/programs. The
# concurrent map write needs a race between requests, so its stack can
# differ between runs. Commands that fail on purpose end in "|| true".
logs:
	mkdir -p $(BIN) $(LOGS)/go1.22
	cd examples/programs && go build -trimpath -o $(BIN)/orders-v1 ./cmd/orders
	cd examples/programs && go build -trimpath -tags v2 -o $(BIN)/orders-v2 ./cmd/orders
	cd examples/programs && go run ./cmd/drive -bin $(BIN)/orders-v1 -out ../logs/orders-v1
	cd examples/programs && go run ./cmd/drive -bin $(BIN)/orders-v2 -out ../logs/orders-v2
	rm -f $(LOGS)/orders-v2-cri.log $(LOGS)/orders-v2-docker.log $(LOGS)/orders-v2-plain.log
	cd examples/programs && go run ./cmd/drive -bin $(BIN)/orders-v2 -scenario healthy -out ../logs/healthy
	cd examples/programs && go run ./cmd/configcheck > ../logs/configcheck.log 2>&1 || true
	cd examples/programs && go test -trimpath -count=1 -tags crashdemo ./pricing/ > ../logs/test-panic.log 2>&1 || true
	cd examples/programs && go test -trimpath -count=1 -json -tags crashdemo ./pricing/ > ../logs/test-panic.json 2>&1 || true
	cd examples/programs && go test -trimpath -count=1 -v ./pricing/ > ../logs/test-pass.log 2>&1
	cd examples/programs && go build -tags broken ./broken/ > ../logs/build-failed.log 2>&1 || true
	cd examples/programs && GOTOOLCHAIN=go1.22.12 go build -trimpath -o $(BIN)/orders-v1-go1.22 ./cmd/orders
	cd examples/programs && go run ./cmd/drive -bin $(BIN)/orders-v1-go1.22 -out ../logs/go1.22/orders-v1
	rm -f $(LOGS)/go1.22/orders-v1-cri.log $(LOGS)/go1.22/orders-v1-docker.log $(LOGS)/go1.22/orders-v1-plain.log
	mkdir -p $(LOGS)/kinds
	cd examples/programs && go build -trimpath -o $(BIN)/crashkinds ./cmd/crashkinds
	for k in nil repanic deadlock stackoverflow; do $(BIN)/crashkinds $$k > $(LOGS)/kinds/$$k.log 2>&1 || true; done
	$(BIN)/crashkinds wait > $(LOGS)/kinds/sigquit.log 2>&1 & pid=$$!; sleep 1; kill -QUIT $$pid; wait $$pid || true
	cd examples/programs && go test -trimpath -count=1 -timeout 1s -tags crashdemo ./slowtest/ > ../logs/kinds/test-timeout.log 2>&1 || true
	cd examples/programs && GOTOOLCHAIN=go1.22.12 go build -trimpath -o $(BIN)/crashkinds-go1.22 ./cmd/crashkinds
	for k in nil repanic deadlock; do $(BIN)/crashkinds-go1.22 $$k > $(LOGS)/go1.22/$$k.log 2>&1 || true; done
	rm -rf $(BIN)
