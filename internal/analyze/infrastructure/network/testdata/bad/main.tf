variable "debug_port" {
  default = 6060
}

locals {
  anywhere = "0.0.0.0/0"
}

resource "aws_vpc_security_group_ingress_rule" "debug" {
  security_group_id = aws_security_group.api.id
  cidr_ipv4         = "0.0.0.0/0"
  from_port         = 6060
  to_port           = 6060
  ip_protocol       = "tcp"
}

resource "aws_vpc_security_group_ingress_rule" "via_defaults" {
  security_group_id = aws_security_group.api.id
  cidr_ipv4         = local.anywhere
  from_port         = var.debug_port
  to_port           = var.debug_port
  ip_protocol       = "tcp"
}

resource "aws_security_group_rule" "everything" {
  type              = "ingress"
  security_group_id = aws_security_group.api.id
  cidr_blocks       = ["10.0.0.0/8", "0.0.0.0/0"]
  from_port         = 0
  to_port           = 0
  protocol          = "-1"
}

resource "aws_security_group" "api" {
  name = "api"

  ingress {
    cidr_blocks = ["0.0.0.0/0"]
    from_port   = 8080
    to_port     = 8080
    protocol    = "tcp"
  }
}

resource "aws_db_instance" "db" {
  publicly_accessible = true
}

resource "aws_lb_listener" "http" {
  protocol = "HTTP"

  default_action {
    type = "forward"
  }
}
