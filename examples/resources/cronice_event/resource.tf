resource "cronice_category" "reports" {
  id    = "reports"
  title = "Reports"
}

resource "cronice_event" "nightly_report" {
  id       = "nightly_report"
  title    = "Nightly report"
  category = cronice_category.reports.id
  target   = "allgrp"
  plugin   = "shellplug"
  params = jsonencode({
    script   = "#!/bin/sh\n\"$CRONICLE_RELEASE_DIR/bin/report\" --nightly\n"
    annotate = 0
    json     = 0
  })
  timing      = { hours = [2], minutes = [30] }
  timezone    = "Europe/Berlin"
  timeout     = 3600
  notify_fail = "ops@example.com"

  # Each job runs as a temporary user of its own, so the Shell Script Plugin serves an event with an identity.
  isolated = true

  identity = {
    provider = "gcp"
    audience = "//iam.googleapis.com/projects/123456789/locations/global/workloadIdentityPools/my-pool/providers/my-provider"
  }

  release = {
    repo  = "my-org/reports"
    asset = "reports-{version}.tar.gz"
    slug  = "reports"
  }
}
