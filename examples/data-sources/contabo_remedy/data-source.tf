data "contabo_remedy" "restart" {
  id = 12345
}

output "restart_result" {
  value = data.contabo_remedy.restart.status
}
