terraform {
  required_providers {
    contabo = {
      source = "ezintz/contabo"
    }
  }
}

# With nothing set here, the four credentials are read from the environment
# (CONTABO_CLIENT_ID, CONTABO_CLIENT_SECRET, CONTABO_API_USER,
# CONTABO_API_PASSWORD) or from ~/.cntb.yaml, the file of Contabo's cntb tool.
provider "contabo" {}
