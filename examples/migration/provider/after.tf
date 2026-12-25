terraform {
  required_providers {
    contabo = {
      source  = "ezintz/contabo"
      version = "~> 0.2"
    }
  }
}

provider "contabo" {
  client_id     = var.contabo_client_id
  client_secret = var.contabo_client_secret
  api_user      = var.contabo_user
  api_password  = var.contabo_password
}
