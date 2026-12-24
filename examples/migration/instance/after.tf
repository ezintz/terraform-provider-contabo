resource "contabo_instance" "web" {
  display_name  = "web"
  product_id    = "V153"
  region        = "EU"
  period        = 6
  image_id      = contabo_image.alpine.id
  default_user  = "root"
  ssh_keys      = [contabo_secret.laptop.id]
  root_password = contabo_secret.root.id
  user_data     = "#cloud-config"
}

output "web_ip" {
  value = contabo_instance.web.ip_config[0].v4[0].ip
}

import {
  to = contabo_instance.web
  id = "100001"
}
