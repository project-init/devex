variable "image" {
  type = string
}

resource "aws_ecs_task_definition" "ok" {
  family = "ok"
  cpu    = 256
  memory = 512
  container_definitions = jsonencode([{
    name             = "app"
    image            = "app:1.2.3"
    healthCheck      = { command = ["CMD", "true"] }
    logConfiguration = { logDriver = "awslogs" }
    environment      = [{ name = "LOG_LEVEL", value = "info" }]
    secrets          = [{ name = "DB_PASSWORD", valueFrom = "arn:aws:ssm:us-east-1:123456789012:parameter/db" }]
  }])
}

resource "aws_ecs_task_definition" "sidecar" {
  family = "sidecar"
  container_definitions = jsonencode([{
    name             = "app"
    image            = "app@sha256:0123456789abcdef"
    essential        = false
    cpu              = 128
    memory           = 256
    logConfiguration = { logDriver = "awslogs" }
  }])
}

resource "aws_ecs_task_definition" "unresolved" {
  family                = "unresolved"
  container_definitions = var.definitions
}

resource "aws_ecs_task_definition" "unresolved_image" {
  family = "unresolved-image"
  cpu    = 256
  memory = 512
  container_definitions = jsonencode([{
    name             = "app"
    image            = var.image
    healthCheck      = { command = ["CMD", "true"] }
    logConfiguration = { logDriver = "awslogs" }
  }])
}
