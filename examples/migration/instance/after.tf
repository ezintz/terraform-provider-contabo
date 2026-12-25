resource "contabo_instance" "web" {
  display_name  = "web"
  product_id    = "V153"
  region        = "EU"
  image_id      = contabo_image.alpine.id
  default_user  = "root"
  ssh_keys      = [contabo_secret.laptop.id]
  root_password = contabo_secret.root.id
  user_data     = "#cloud-config"

  # For a server in a private network. Contabo's provider ordered the add-on by
  # itself; without this line it could be ordered again later.
  private_networking_add_on = true

  # Refuses any plan that would cancel the server.
  lifecycle {
    prevent_destroy = true
  }
}

output "web_ip" {
  value = contabo_instance.web.ip_config.v4.ip
}

import {
  to = contabo_instance.web
  id = "100001"
}
