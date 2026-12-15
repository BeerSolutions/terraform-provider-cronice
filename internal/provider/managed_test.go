package provider

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/BeerSolutions/terraform-provider-cronice/internal/client"
)

// The objects of the provider carry managed_by, so that only the apply key (which manages "terraform" on the
// test server) changes or deletes them. Another administrator key, as the web UI of an administrator, may only
// switch them on and off. managed = false takes the marker off, before a removed block hands them back.
func TestAccManaged_lockAndRelease(t *testing.T) {
	ctx := context.Background()
	var other *client.Client
	// (in the first step, so that nothing is made when Terraform is too old for the test)
	setUp := func() {
		other = testOtherAdminClient(t)
		// The removed blocks leave the objects in Cronice.
		t.Cleanup(func() {
			c := testClient(t)
			if err := c.DeleteEvent(ctx, "acc_mgd_event"); err != nil && !client.IsNotFound(err) {
				t.Error(err)
			}
			if _, err := c.GetCategory(ctx, "acc_mgd_cat"); err == nil {
				if err := c.DeleteCategory(ctx, "acc_mgd_cat"); err != nil {
					t.Error(err)
				}
			}
		})
	}
	config := `
resource "cronice_category" "test" {
  id      = "acc_mgd_cat"
  title   = "Managed category"
  managed = %[1]t
}

resource "cronice_event" "test" {
  id       = "acc_mgd_event"
  title    = "Managed event"
  category = cronice_category.test.id
  target   = "allgrp"
  plugin   = "shellplug"
  managed  = %[1]t
}
`
	removed := `
removed {
  from = cronice_event.test
  lifecycle {
    destroy = false
  }
}

removed {
  from = cronice_category.test
  lifecycle {
    destroy = false
  }
}
`
	eventID, categoryID := "acc_mgd_event", "acc_mgd_cat"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviders,
		// removed blocks
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_7_0)},
		Steps: []resource.TestStep{
			{
				PreConfig: setUp,
				Config:    fmt.Sprintf(config, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("cronice_event.test", "managed", "true"),
					resource.TestCheckResourceAttr("cronice_category.test", "managed", "true"),
					checkEvent(t, &eventID, map[string]any{"managed_by": "terraform"}),
					checkCategory(t, categoryID, map[string]any{"managed_by": "terraform"}),
					expectRefused(&other, "update_event", client.Object{"id": eventID, "title": "Changed"},
						`managed by 'terraform', so only its manager can change title`),
					expectRefused(&other, "update_event", client.Object{"id": eventID, "managed_by": ""},
						`Only the API Key that manages 'terraform'`),
					expectRefused(&other, "delete_event", client.Object{"id": eventID}, `only its manager can delete it`),
					expectRefused(&other, "update_category", client.Object{"id": categoryID, "title": "Changed"},
						`only its manager can change title`),
					expectRefused(&other, "delete_category", client.Object{"id": categoryID}, `only its manager can delete it`),
				),
			},
			{
				// Switching the event off stays open to everyone, and the next apply switches it on again.
				PreConfig: func() {
					if err := other.UpdateEvent(ctx, client.Object{"id": eventID, "enabled": 0}); err != nil {
						t.Fatal(err)
					}
				},
				Config: fmt.Sprintf(config, true),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("cronice_event.test", plancheck.ResourceActionUpdate)},
				},
				Check: checkEvent(t, &eventID, map[string]any{"enabled": 1, "managed_by": "terraform"}),
			},
			{
				// first take the marker off
				Config: fmt.Sprintf(config, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("cronice_event.test", "managed", "false"),
					checkEvent(t, &eventID, map[string]any{"managed_by": ""}),
					checkCategory(t, categoryID, map[string]any{"managed_by": ""}),
				),
			},
			{
				// then forget the objects: they stay in Cronice, and the web UI edits them again
				Config: removed,
				Check: func(*terraform.State) error {
					if err := other.UpdateEvent(ctx, client.Object{"id": eventID, "title": "Edited in the UI"}); err != nil {
						return err
					}
					return other.UpdateCategory(ctx, client.Object{"id": categoryID, "title": "Edited in the UI"})
				},
			},
		},
	})
}

// Importing an event takes it over: the first apply marks it, and only that.
func TestAccManaged_import(t *testing.T) {
	ctx := context.Background()
	c := testClient(t)
	id, err := c.CreateEvent(ctx, client.Object{"id": "acc_mgd_import", "title": "Made in the UI", "enabled": 1,
		"category": "general", "target": "allgrp", "plugin": "shellplug"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := c.DeleteEvent(ctx, id); err != nil && !client.IsNotFound(err) {
			t.Error(err)
		}
	})
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviders,
		CheckDestroy:             checkEventsDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: `
import {
  to = cronice_event.test
  id = "acc_mgd_import"
}

resource "cronice_event" "test" {
  id       = "acc_mgd_import"
  title    = "Made in the UI"
  category = "general"
  target   = "allgrp"
  plugin   = "shellplug"
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("cronice_event.test", plancheck.ResourceActionUpdate)},
				},
				Check: checkEvent(t, &id, map[string]any{"managed_by": "terraform", "title": "Made in the UI"}),
			},
		},
	})
}

// The manager of the provider must be the one of the apply key.
func TestAccManaged_otherManagerName(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviders,
		CheckDestroy:             checkCategoriesDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: `
provider "cronice" {
  manager = "someone-else"
}

resource "cronice_category" "test" {
  id    = "acc_mgd_name"
  title = "Other manager"
}
`,
				ExpectError: regexp.MustCompile(`manages\s+'terraform',\s+not\s+'someone-else'`),
			},
		},
	})
}

// testOtherAdminClient makes a second administrator key, which manages nothing, for the duration of the test.
func testOtherAdminClient(t *testing.T) *client.Client {
	t.Helper()
	ctx := context.Background()
	key := fmt.Sprintf("accother%d", os.Getpid())
	var resp struct {
		ID string `json:"id"`
	}
	err := testClient(t).Call(ctx, "create_api_key", client.Object{"title": "acceptance other admin", "key": key,
		"active": 1, "privileges": client.Object{"admin": 1}}, &resp)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := testClient(t).Call(ctx, "delete_api_key", client.Object{"id": resp.ID}, nil); err != nil {
			t.Error(err)
		}
	})
	c, err := client.New(os.Getenv("CRONICE_ENDPOINT"), key, nil, "acceptance-tests")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// expectRefused checks that Cronice refuses the call of *c with an error that matches pattern.
func expectRefused(c **client.Client, name string, params client.Object, pattern string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		err := (*c).Call(context.Background(), name, params, nil)
		if err == nil {
			return fmt.Errorf("%s %v was not refused", name, params)
		}
		if !regexp.MustCompile(pattern).MatchString(err.Error()) {
			return fmt.Errorf("%s %v: unexpected error: %w", name, params, err)
		}
		return nil
	}
}
