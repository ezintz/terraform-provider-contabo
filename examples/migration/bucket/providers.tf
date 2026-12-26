terraform {
  required_providers {
    contabo = {
      source  = "ezintz/contabo"
      version = "~> 0.3"
    }
    contabo-official = {
      source = "contabo/contabo"
    }
  }
}

provider "contabo" {
  client_id     = var.contabo_client_id
  client_secret = var.contabo_client_secret
  api_user      = var.contabo_user
  api_password  = var.contabo_password
}

provider "contabo-official" {
  oauth2_client_id     = var.contabo_client_id
  oauth2_client_secret = var.contabo_client_secret
  oauth2_user          = var.contabo_user
  oauth2_pass          = var.contabo_password
}
