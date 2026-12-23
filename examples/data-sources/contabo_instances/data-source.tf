data "contabo_instances" "running_in_europe" {
  region = "EU"
  status = "running"
}

output "addresses" {
  value = { for s in data.contabo_instances.running_in_europe.instances : s.name => s.ip_config.v4.ip }
}
