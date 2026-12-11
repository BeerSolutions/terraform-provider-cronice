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

func TestAccCategory_lifecycle(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviders,
		CheckDestroy:             checkCategoriesDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: `
resource "cronice_category" "test" {
  id           = "acc_reports"
  title        = "Reports"
  description  = "Nightly reports."
  max_children = 2
  notify_fail  = "ops@example.com"
  color        = "blue"
}

resource "cronice_event" "test" {
  title    = "Acceptance in a category"
  category = cronice_category.test.id
  target   = "allgrp"
  plugin   = "shellplug"
}
`,
				Check: checkCategory(t, "acc_reports", map[string]any{
					"title": "Reports", "enabled": json.Number("1"), "max_children": json.Number("2"),
					"notify_fail": "ops@example.com", "color": "blue",
				}),
			},
			{
				ResourceName:      "cronice_category.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Removed settings return to their defaults.
				Config: `
resource "cronice_category" "test" {
  id      = "acc_reports"
  title   = "Reports"
  enabled = false
}
`,
				Check: checkCategory(t, "acc_reports", map[string]any{
					"enabled": json.Number("0"), "description": "", "max_children": json.Number("0"),
					"notify_fail": "", "color": "plain",
				}),
			},
		},
	})
}

// A category made in the web UI imports without changes. create_category does not refuse an ID that exists,
// so the provider does.
func TestAccCategory_existing(t *testing.T) {
	testCall(t, "create_category", client.Object{"id": "acc_manual", "title": "Manual", "max_children": 0, "enabled": 1})
	config := `
resource "cronice_category" "%s" {
  id    = "acc_manual"
  title = "Manual"
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviders,
		CheckDestroy:             checkCategoriesDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config:      fmt.Sprintf(config, "duplicate"),
				ExpectError: regexp.MustCompile(`Category ID already exists: acc_manual`),
			},
			{
				Config: "import {\n  to = cronice_category.imported\n  id = \"acc_manual\"\n}\n" + fmt.Sprintf(config, "imported"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("cronice_category.imported", plancheck.ResourceActionNoop)},
				},
			},
		},
	})
}

// A category of a configuration source (apply_config) can be imported, but Cronice refuses to change it
// anywhere but in its source.
func TestAccCategory_managedByConfigurationSource(t *testing.T) {
	applyConfig := func(categories []client.Object) {
		testCall(t, "apply_config", client.Object{"source": "example/config", "events": []client.Object{}, "categories": categories})
	}
	applyConfig([]client.Object{{"id": "acc_managed", "title": "Managed", "enabled": true}})
	config := `
import {
  to = cronice_category.test
  id = "acc_managed"
}

resource "cronice_category" "test" {
  id    = "acc_managed"
  title = "%s"
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviders,
		CheckDestroy:             checkCategoriesDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(config, "Managed"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("cronice_category.test", plancheck.ResourceActionNoop)},
				},
			},
			{
				Config:      fmt.Sprintf(config, "Renamed"),
				ExpectError: regexp.MustCompile(`managed by the configuration source\s+'example/config'`),
			},
			{
				// Only its source deletes it; then Terraform forgets it.
				PreConfig: func() { applyConfig([]client.Object{}) },
				Config:    `# no resources`,
			},
		},
	})
}

func checkCategory(t *testing.T, id string, want map[string]any) resource.TestCheckFunc {
	return func(*terraform.State) error {
		category, err := testClient(t).GetCategory(context.Background(), id)
		if err != nil {
			return err
		}
		for key, value := range want {
			got, _ := json.Marshal(category[key])
			expected, _ := json.Marshal(value)
			if string(got) != string(expected) {
				return fmt.Errorf("category %s: %s is %s, want %s", id, key, got, expected)
			}
		}
		return nil
	}
}

func checkCategoriesDestroyed(t *testing.T) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "cronice_category" {
				continue
			}
			_, err := testClient(t).GetCategory(context.Background(), rs.Primary.ID)
			if err == nil {
				return fmt.Errorf("category %s still exists", rs.Primary.ID)
			}
			if !client.IsNotFound(err) {
				return err
			}
		}
		return nil
	}
}
