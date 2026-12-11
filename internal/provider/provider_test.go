package provider

import (
	"context"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"

	"github.com/BeerSolutions/terraform-provider-cronice/internal/client"
)

// The acceptance tests need a disposable Cronice server (scripts/cronice-test-server.sh), with CRONICE_ENDPOINT
// and an administrator CRONICE_API_KEY in the environment, and TF_ACC=1.

var testAccProviders = map[string]func() (tfprotov6.ProviderServer, error){
	"cronice": providerserver.NewProtocol6WithError(New("test")()),
}

func testAccPreCheck(t *testing.T) {
	t.Helper()
	for _, env := range []string{"CRONICE_ENDPOINT", "CRONICE_API_KEY"} {
		if os.Getenv(env) == "" {
			t.Fatalf("%s must be set for acceptance tests", env)
		}
	}
}

// testClient calls the test server directly, the way a user of the web UI or another API client would.
func testClient(t *testing.T) *client.Client {
	t.Helper()
	c, err := client.New(os.Getenv("CRONICE_ENDPOINT"), os.Getenv("CRONICE_API_KEY"), nil, "acceptance-tests")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func testCall(t *testing.T, name string, params client.Object) {
	t.Helper()
	if err := testClient(t).Call(context.Background(), name, params, nil); err != nil {
		t.Fatal(err)
	}
}
