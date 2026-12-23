data "contabo_instance" "web" {
  id = 12345
}

output "address" {
  value = data.contabo_instance.web.ip_config.v4.ip
}
