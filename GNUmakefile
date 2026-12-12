default: build

build:
	go build -o terraform-provider-aqs .

install:
	go install .

# Runs the acceptance tests against the built-in fake API; needs terraform on PATH.
test:
	TF_ACC=1 go test ./... -count=1

# Runs against the real AQS Cloud API with AQS_TOKEN: creates billable
# resources (a small container stack and a small VM) and destroys them.
test-live:
	TF_ACC=1 AQS_LIVE_TEST=1 go test ./internal/provider -run 'TestLive' -count=1 -v -timeout 60m

# Runs the live tests with a version the Terraform Registry serves, as a
# user's `terraform init` gets it: make test-published VERSION=0.1.2
test-published:
	TF_ACC=1 AQS_LIVE_TEST=1 AQS_PUBLISHED_VERSION=$(VERSION) go test ./internal/provider -run 'TestPublished' -count=1 -v -timeout 60m

docs:
	go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs@v0.25.0 generate --provider-name aqs

.PHONY: default build install test test-live test-published docs
