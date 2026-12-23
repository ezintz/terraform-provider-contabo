# Applying this orders a server that Contabo bills. Destroying it cancels the
# server to the end of its term.
resource "contabo_instance" "web" {
  display_name = "web"
  product_id   = "V153"
  region       = "EU"

  # Changing any of these installs the server again and erases its disk.
  image_id     = "afecbb85-e2fc-46f0-9684-b46b1faf00bb"
  default_user = "admin"
  ssh_keys     = [contabo_secret.laptop.id]
  user_data    = file("${path.module}/cloud-init.yaml")

  power_state = "running"

  timeouts {
    create = "90m"
  }

  lifecycle {
    prevent_destroy = true
  }
}

resource "contabo_secret" "laptop" {
  name  = "laptop"
  type  = "ssh"
  value = file("~/.ssh/id_ed25519.pub")
}
