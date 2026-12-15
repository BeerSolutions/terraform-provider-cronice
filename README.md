# Terraform Provider for Cronice

A Terraform provider for [Cronice](https://github.com/BeerSolutions/Cronice), a distributed task scheduler and job runner: manage its events and categories as code.

- `cronice_event`: an event of the schedule, with its timing, Plugin parameters, limits and notifications, its [workload identity](https://github.com/BeerSolutions/Cronice/blob/master/docs/WorkloadIdentity.md) and its [release source](https://github.com/BeerSolutions/Cronice/blob/master/docs/Releases.md).
- `cronice_category`: a category of events.

Existing events and categories can be imported by ID and keep it, so their history, chain reactions and the subject of their workload identity tokens stay the same. The documentation is in [docs/](docs/index.md).

## Requirements

- Cronice 1.6.0 or later, in which an API Key can manage events and categories (the **Manages** field of the key).
- Terraform 1.5 or later for `import` blocks; the provider itself runs on any Terraform 1.x.

## Usage

```terraform
terraform {
  required_providers {
    cronice = {
      source = "BeerSolutions/cronice"
    }
  }
}

provider "cronice" {
  endpoint = "https://cronice.example.com" # or CRONICE_ENDPOINT
  # api_key from CRONICE_API_KEY
}

resource "cronice_event" "nightly_report" {
  id       = "nightly_report"
  title    = "Nightly report"
  category = "general"
  target   = "allgrp"
  plugin   = "shellplug"
  params   = jsonencode({ script = "#!/bin/sh\n/opt/reports/run.sh --nightly\n", annotate = 0, json = 0 })
  timing   = { hours = [2], minutes = [30] }
}
```

A plan needs only a valid API Key; an apply needs one with the `admin` privilege that manages `terraform` (see [API Keys](docs/index.md#api-keys)). Cronice shows the objects of the provider read-only in its web UI; see [Removing Objects from Terraform](docs/index.md#removing-objects-from-terraform) for handing one back.

## Development

Requires Go (the version in `go.mod`), Node.js 22 or later and Terraform.

```sh
make build      # compile
make lint       # golangci-lint
make generate   # format the examples and regenerate docs/
make testacc    # acceptance tests against a disposable Cronice server
```

`make testacc` downloads the pinned Cronice release, checks its SHA-256, and runs it on `127.0.0.1:3912` with the scheduler off and an administrator API Key that manages `terraform`, then stops it ([scripts/cronice-test-server.sh](scripts/cronice-test-server.sh)). Never run the tests against a server that holds real events.

## Releasing

A tag `v<version>` on `main` runs the [release workflow](.github/workflows/release.yml): GoReleaser builds the archives, signs the checksums with the GPG key from the `release` environment (secrets `GPG_PRIVATE_KEY` and `GPG_PASSPHRASE`) and publishes a GitHub Release, which the Terraform Registry picks up. The public part of that key must be registered with the namespace in the registry.

## License

[MIT](LICENSE.md)
