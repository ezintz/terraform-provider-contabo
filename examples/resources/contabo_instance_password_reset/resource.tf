resource "contabo_instance_password_reset" "web" {
  instance_id   = 12345
  root_password = contabo_secret.admin.id

  # The id of the secret stays the same when its value changes.
  triggers = {
    password_version = contabo_secret.admin.value_wo_version
  }
}

variable "admin_password" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "contabo_secret" "admin" {
  name             = "admin"
  type             = "password"
  value_wo         = var.admin_password
  value_wo_version = 1
}
