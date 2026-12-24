resource "contabo_secret" "root" {
  name  = "root"
  type  = "password"
  value = var.root_password
}

resource "contabo_secret" "laptop" {
  name  = "laptop"
  type  = "ssh"
  value = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExampleExampleExampleExampleExampleExample jane"
}

import {
  to = contabo_secret.root
  id = "20001"
}

import {
  to = contabo_secret.laptop
  id = "20002"
}
