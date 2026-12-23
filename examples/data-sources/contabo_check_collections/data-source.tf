data "contabo_check_collections" "server" {
  object_id = "23456"
}

output "runs" {
  value = { for run in data.contabo_check_collections.server.check_collections : run.id => run.status }
}
