resource "cronice_category" "reports" {
  id           = "reports"
  title        = "Reports"
  description  = "Nightly and weekly reports."
  max_children = 2
  notify_fail  = "ops@example.com"
  color        = "blue"
}
