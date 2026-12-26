resource "aws_ecs_task_definition" "nohealth" {
  family = "nohealth"
  cpu    = 256
  memory = 512
  container_definitions = jsonencode([{
    name             = "app"
    image            = "nginx:1.25"
    logConfiguration = { logDriver = "awslogs" }
  }])
}

resource "aws_ecs_task_definition" "latest" {
  family = "latest"
  cpu    = 256
  memory = 512
  container_definitions = jsonencode([{
    name             = "app"
    image            = "registry.example.com:5000/app"
    healthCheck      = { command = ["CMD", "true"] }
    logConfiguration = { logDriver = "awslogs" }
  }])
}

resource "aws_ecs_task_definition" "nolog" {
  family = "nolog"
  cpu    = 256
  memory = 512
  container_definitions = <<JSON
[{"name": "app", "image": "app:1", "healthCheck": {"command": ["CMD", "true"]}}]
JSON
}

resource "aws_ecs_task_definition" "privileged" {
  family = "privileged"
  cpu    = 256
  memory = 512
  container_definitions = jsonencode([{
    name             = "app"
    image            = "app:1"
    privileged       = true
    healthCheck      = { command = ["CMD", "true"] }
    logConfiguration = { logDriver = "awslogs" }
  }])
}

resource "aws_ecs_task_definition" "secret" {
  family = "secret"
  cpu    = 256
  memory = 512
  container_definitions = jsonencode([{
    name             = "app"
    image            = "app:1"
    healthCheck      = { command = ["CMD", "true"] }
    logConfiguration = { logDriver = "awslogs" }
    environment      = [{ name = "DB_PASSWORD", value = "hunter2" }]
  }])
}

resource "aws_ecs_task_definition" "nosize" {
  family = "nosize"
  container_definitions = jsonencode([{
    name             = "app"
    image            = "app:1"
    healthCheck      = { command = ["CMD", "true"] }
    logConfiguration = { logDriver = "awslogs" }
  }])
}
