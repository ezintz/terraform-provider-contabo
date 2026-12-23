# A public SSH key is no secret, so it may be stored in the state.
resource "contabo_secret" "laptop" {
  name  = "laptop"
  type  = "ssh"
  value = file("~/.ssh/id_ed25519.pub")
}

# A password is given write-only: OpenTofu sends it to Contabo and keeps it in
# neither plan nor state.
variable "root_password" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "contabo_secret" "root" {
  name     = "root"
  type     = "password"
  value_wo = var.root_password
  # Raise this number to send a new password.
  value_wo_version = 1
}
