terraform {
  required_providers {
    aqs = {
      source = "aqs-cloud/aqs"
    }
  }
}

# The token is read from the AQS_TOKEN environment variable.
provider "aqs" {}
