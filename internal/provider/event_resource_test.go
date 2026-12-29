package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/BeerSolutions/terraform-provider-cronice/internal/client"
)

const eventLifecycleConfig = `
resource "cronice_event" "test" {
  title    = "Acceptance lifecycle"
  category = "general"
  target   = "allgrp"
  plugin   = "shellplug"
  params   = jsonencode({ script = "#!/bin/sh\necho one\n", annotate = 0, json = 0 })
  timing   = { hours = [3], minutes = [15, 45] }
  timezone = "Europe/Berlin"
}
`

const eventLifecycleChangedConfig = `
resource "cronice_event" "test" {
  title        = "Acceptance lifecycle"
  enabled      = false
  category     = "general"
  target       = "allgrp"
  plugin       = "shellplug"
  params       = jsonencode({ script = "#!/bin/sh\necho two\n", annotate = 1, json = 0 })
  timezone     = "Europe/Berlin"
  max_children = 1
  retries      = 2
  notes        = "Runs on demand only."
}
`

func TestAccEvent_lifecycle(t *testing.T) {
	var id string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviders,
		CheckDestroy:             checkEventsDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: eventLifecycleConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrWith("cronice_event.test", "id", func(value string) error {
						id = value
						return nil
					}),
					resource.TestCheckResourceAttr("cronice_event.test", "enabled", "true"),
					resource.TestCheckResourceAttr("cronice_event.test", "algo", "random"),
					resource.TestCheckResourceAttr("cronice_event.test", "queue_max", "0"),
					resource.TestCheckResourceAttr("cronice_event.test", "timing.minutes.#", "2"),
					resource.TestCheckNoResourceAttr("cronice_event.test", "timing.days"),
					checkEvent(t, &id, map[string]any{
						"enabled":  json.Number("1"),
						"timing":   map[string]any{"hours": []any{json.Number("3")}, "minutes": []any{json.Number("15"), json.Number("45")}},
						"identity": false,
						"release":  "",
					}),
				),
			},
			{
				ResourceName:      "cronice_event.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Removing timing makes the event run on demand; the other removed defaults are sent too.
				Config: eventLifecycleChangedConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("cronice_event.test", "timing"),
					checkEvent(t, &id, map[string]any{
						"enabled":      json.Number("0"),
						"timing":       false,
						"max_children": json.Number("1"),
						"retries":      json.Number("2"),
						"notes":        "Runs on demand only.",
						"params":       map[string]any{"script": "#!/bin/sh\necho two\n", "annotate": json.Number("1"), "json": json.Number("0")},
					}),
				),
			},
			{
				// An edit in the web UI is drift, which the next apply reverts.
				PreConfig: func() {
					testCall(t, "update_event", client.Object{"id": id, "title": "Changed in the web UI", "enabled": 1})
				},
				Config: eventLifecycleChangedConfig,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("cronice_event.test", plancheck.ResourceActionUpdate)},
				},
				Check: checkEvent(t, &id, map[string]any{"title": "Acceptance lifecycle", "enabled": json.Number("0")}),
			},
			{
				// An event deleted outside of Terraform is created again. Without an ID in the configuration,
				// Cronice gives it a new one.
				PreConfig: func() { testCall(t, "delete_event", client.Object{"id": id}) },
				Config:    eventLifecycleChangedConfig,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("cronice_event.test", plancheck.ResourceActionCreate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrWith("cronice_event.test", "id", func(value string) error {
						id = value
						return nil
					}),
					checkEvent(t, &id, map[string]any{"title": "Acceptance lifecycle", "notes": "Runs on demand only."}),
				),
			},
		},
	})
}

func TestAccEvent_identityAndRelease(t *testing.T) {
	id := "acc_identity"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviders,
		CheckDestroy:             checkEventsDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: `
resource "cronice_event" "test" {
  id       = "acc_identity"
  title    = "Acceptance identity"
  category = "general"
  target   = "allgrp"
  plugin   = "identityplug"
  params   = jsonencode({ script = "#!/bin/sh\n\"$CRONICLE_RELEASE_DIR/run.sh\"\n", annotate = 0, json = 0 })
  identity = {
    provider        = "gcp"
    audience        = "//iam.googleapis.com/projects/1/locations/global/workloadIdentityPools/pool/providers/provider"
    service_account = "job@example.iam.gserviceaccount.com"
    token_lifetime  = 3600
  }
  release = {
    repo  = "example/app"
    asset = "app-{version}.tar.gz"
    slug  = "app"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cronice_event.test", "id", id),
					resource.TestCheckResourceAttr("cronice_event.test", "release.provider", "github"),
					checkEvent(t, &id, map[string]any{
						"identity": map[string]any{
							"provider":        "gcp",
							"audience":        "//iam.googleapis.com/projects/1/locations/global/workloadIdentityPools/pool/providers/provider",
							"service_account": "job@example.iam.gserviceaccount.com",
							"token_lifetime":  json.Number("3600"),
						},
						"release": map[string]any{"provider": "github", "repo": "example/app", "asset": "app-{version}.tar.gz", "slug": "app"},
					}),
				),
			},
			{
				ResourceName:      "cronice_event.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Without an identity, the event must use a Plugin that runs jobs as another user.
				Config: `
resource "cronice_event" "test" {
  id       = "acc_identity"
  title    = "Acceptance identity"
  category = "general"
  target   = "allgrp"
  plugin   = "shellplug"
  params   = jsonencode({ script = "#!/bin/sh\necho no identity\n", annotate = 0, json = 0 })
}
`,
				Check: checkEvent(t, &id, map[string]any{"identity": false, "release": "", "plugin": "shellplug"}),
			},
		},
	})
}

// An isolated event runs each job as a temporary user, so the Shell Script Plugin, whose jobs run as the user of
// Cronice, serves an event with an identity. Without isolation Cronice refuses that, and isolation excludes detached.
func TestAccEvent_isolated(t *testing.T) {
	id := "acc_isolated"
	config := func(isolated, detached bool) string {
		return fmt.Sprintf(`
resource "cronice_event" "test" {
  id       = "acc_isolated"
  title    = "Acceptance isolated"
  category = "general"
  target   = "allgrp"
  plugin   = "shellplug"
  params   = jsonencode({ script = "#!/bin/sh\n\"$CRONICLE_RELEASE_DIR/run.sh\"\n", annotate = 0, json = 0 })
  isolated = %t
  detached = %t
  identity = {
    provider = "gcp"
    audience = "//iam.googleapis.com/projects/1/locations/global/workloadIdentityPools/pool/providers/provider"
  }
}
`, isolated, detached)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviders,
		CheckDestroy:             checkEventsDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: config(true, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cronice_event.test", "isolated", "true"),
					checkEvent(t, &id, map[string]any{"isolated": json.Number("1"), "plugin": "shellplug"}),
				),
			},
			{
				ResourceName:      "cronice_event.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config:      config(false, false),
				ExpectError: regexp.MustCompile(`cannot run as the user\s+that\s+Cronice runs as`),
			},
			{
				Config:      config(true, true),
				ExpectError: regexp.MustCompile(`An isolated event cannot\s+be\s+detached`),
			},
			{
				// The failed changes left the event as it was.
				Config: config(true, false),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("cronice_event.test", plancheck.ResourceActionNoop)},
				},
				Check: checkEvent(t, &id, map[string]any{"isolated": json.Number("1"), "detached": json.Number("0")}),
			},
		},
	})
}

// Only an isolated event has a persistent directory, and removing the attribute turns it off.
func TestAccEvent_keepState(t *testing.T) {
	id := "acc_keep_state"
	config := func(extra string) string {
		return fmt.Sprintf(`
resource "cronice_event" "test" {
  id       = "acc_keep_state"
  title    = "Acceptance keep state"
  category = "general"
  target   = "allgrp"
  plugin   = "shellplug"
  params   = jsonencode({ script = "#!/bin/sh\ndate > \"$CRONICLE_STATE_DIR/last\"\n", annotate = 0, json = 0 })
  %s
}
`, extra)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviders,
		CheckDestroy:             checkEventsDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config:      config("keep_state = true"),
				ExpectError: regexp.MustCompile(`Only an isolated event can\s+have`),
			},
			{
				Config: config("isolated = true\n  keep_state = true"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cronice_event.test", "keep_state", "true"),
					checkEvent(t, &id, map[string]any{"keep_state": json.Number("1")}),
				),
			},
			{
				ResourceName:      "cronice_event.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: config("isolated = true"),
				Check:  checkEvent(t, &id, map[string]any{"isolated": json.Number("1"), "keep_state": json.Number("0")}),
			},
		},
	})
}

// An event made in the web UI imports without changes, and the import writes nothing to Cronice. The UI saves
// every property; an event saved by an older version or an API client may leave some out. (With managed left
// at its default, the first apply marks the event, see TestAccManaged_import.)
func TestAccEvent_importManual(t *testing.T) {
	ctx := context.Background()
	c := testClient(t)
	full := client.Object{
		"id": "acc_manual_full", "title": "Manual full", "enabled": 1, "category": "general", "target": "allgrp",
		"plugin": "shellplug", "params": client.Object{"script": "#!/bin/sh\ncd /opt/jobs/app && ./run.sh <input\n", "annotate": 0, "json": 0},
		"timing": client.Object{"minutes": []int{10, 40}}, "timezone": "Europe/Warsaw", "algo": "random",
		"multiplex": 0, "stagger": 0, "max_children": 1, "timeout": 3600, "catch_up": 0, "detached": 0, "isolated": 0,
		"queue": 0, "queue_max": 1000, "chain": "", "chain_error": "", "notify_success": "", "notify_fail": "",
		"web_hook": "", "cpu_limit": 0, "cpu_sustain": 0, "memory_limit": 0, "memory_sustain": 0,
		"log_max_size": 0, "retries": 0, "retry_delay": 0, "notes": "",
	}
	sparse := client.Object{
		"id": "acc_manual_sparse", "title": "Manual sparse", "enabled": 1, "category": "general",
		"target": "allgrp", "plugin": "shellplug",
	}
	modified := map[string]string{}
	for _, event := range []client.Object{full, sparse} {
		id, err := c.CreateEvent(ctx, event)
		if err != nil {
			t.Fatal(err)
		}
		saved, err := c.GetEvent(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		modified[id] = fmt.Sprint(saved["modified"])
		t.Cleanup(func() {
			if err := c.DeleteEvent(ctx, id); err != nil && !client.IsNotFound(err) {
				t.Error(err)
			}
		})
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviders,
		CheckDestroy:             checkEventsDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: `
import {
  to = cronice_event.full
  id = "acc_manual_full"
}

resource "cronice_event" "full" {
  id           = "acc_manual_full"
  title        = "Manual full"
  category     = "general"
  target       = "allgrp"
  plugin       = "shellplug"
  params       = jsonencode({ script = "#!/bin/sh\ncd /opt/jobs/app && ./run.sh <input\n", annotate = 0, json = 0 })
  timing       = { minutes = [10, 40] }
  timezone     = "Europe/Warsaw"
  max_children = 1
  timeout      = 3600
  queue_max    = 1000
  managed      = false
}

import {
  to = cronice_event.sparse
  id = "acc_manual_sparse"
}

resource "cronice_event" "sparse" {
  id       = "acc_manual_sparse"
  title    = "Manual sparse"
  category = "general"
  target   = "allgrp"
  plugin   = "shellplug"
  managed  = false
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("cronice_event.full", plancheck.ResourceActionNoop),
						plancheck.ExpectResourceAction("cronice_event.sparse", plancheck.ResourceActionNoop),
					},
				},
				Check: func(*terraform.State) error {
					for id, before := range modified {
						saved, err := c.GetEvent(ctx, id)
						if err != nil {
							return err
						}
						if after := fmt.Sprint(saved["modified"]); after != before {
							return fmt.Errorf("event %s was saved during the import (modified %s, then %s)", id, before, after)
						}
					}
					return nil
				},
			},
		},
	})
}

// checkEvent compares properties of the event, as get_event returns them, with want.
func checkEvent(t *testing.T, id *string, want map[string]any) resource.TestCheckFunc {
	return func(*terraform.State) error {
		event, err := testClient(t).GetEvent(context.Background(), *id)
		if err != nil {
			return err
		}
		for key, value := range want {
			got, _ := json.Marshal(event[key])
			expected, _ := json.Marshal(value)
			if string(got) != string(expected) {
				return fmt.Errorf("event %s: %s is %s, want %s", *id, key, got, expected)
			}
		}
		return nil
	}
}

func checkEventsDestroyed(t *testing.T) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "cronice_event" {
				continue
			}
			_, err := testClient(t).GetEvent(context.Background(), rs.Primary.ID)
			if err == nil {
				return fmt.Errorf("event %s still exists", rs.Primary.ID)
			}
			if !client.IsNotFound(err) {
				return err
			}
		}
		return nil
	}
}
