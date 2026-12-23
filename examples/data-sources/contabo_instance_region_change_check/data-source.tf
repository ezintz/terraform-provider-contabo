data "contabo_instance_region_change_check" "web" {
  instance_id = 12345
}

output "may_move" {
  value = data.contabo_instance_region_change_check.web.allowed
}
