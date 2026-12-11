terraform {
  required_providers {
    cronice = {
      source = "BeerSolutions/cronice"
    }
  }
}

# The API Key comes from the CRONICE_API_KEY environment variable.
provider "cronice" {
  endpoint = "https://cronice.example.com"
}
