package provider

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// When reading an event or a category back after creating it fails, Terraform keeps it as tainted and replaces
// it on the next apply, instead of losing track of it and creating a second one.
func TestAccCreate_readFailsAfterCreate(t *testing.T) {
	testAccPreCheck(t)
	proxy := failReadAfterCreate(t)
	config := fmt.Sprintf(`
provider "cronice" {
  endpoint = %q
}

resource "cronice_category" "test" {
  id    = "acc_flaky"
  title = "Flaky"
}

resource "cronice_event" "test" {
  title    = "Acceptance read after create"
  category = "general"
  target   = "allgrp"
  plugin   = "shellplug"
}
`, proxy.URL)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProviders,
		CheckDestroy: func(s *terraform.State) error {
			if err := checkEventsDestroyed(t)(s); err != nil {
				return err
			}
			return checkCategoriesDestroyed(t)(s)
		},
		Steps: []resource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile(`Reading the (event|category) after the change failed`),
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("cronice_category.test", plancheck.ResourceActionDestroyBeforeCreate),
						plancheck.ExpectResourceAction("cronice_event.test", plancheck.ResourceActionDestroyBeforeCreate),
					},
				},
			},
		},
	})
}

// failReadAfterCreate starts a proxy to the test server that answers the read after the first create of an event
// and of a category with HTTP 502, like a gateway that drops a request.
func failReadAfterCreate(t *testing.T) *httptest.Server {
	t.Helper()
	target, err := url.Parse(os.Getenv("CRONICE_ENDPOINT"))
	if err != nil {
		t.Fatal(err)
	}
	reads := map[string]string{"create_event": "get_event", "create_category": "get_categories"}
	var mu sync.Mutex
	failing, armed := map[string]bool{}, map[string]bool{}
	proxy := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(target) }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/app/"), "/v1")
		mu.Lock()
		fail := failing[call]
		failing[call] = false
		if read, ok := reads[call]; ok && !armed[call] {
			failing[read], armed[call] = true, true
		}
		mu.Unlock()
		if fail {
			http.Error(w, "bad gateway", http.StatusBadGateway)
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return server
}
