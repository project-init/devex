variable "port" {}

variable "cidr" {}

resource "aws_vpc_security_group_ingress_rule" "from_sg" {
  referenced_security_group_id = aws_security_group.other.id
  from_port                    = 6060
  to_port                      = 6060
  ip_protocol                  = "tcp"
}

resource "aws_vpc_security_group_ingress_rule" "private" {
  cidr_ipv4   = "10.0.0.0/8"
  from_port   = 22
  to_port     = 22
  ip_protocol = "tcp"
}

resource "aws_vpc_security_group_ingress_rule" "web" {
  cidr_ipv4   = "0.0.0.0/0"
  from_port   = 443
  to_port     = 443
  ip_protocol = "tcp"
}

resource "aws_vpc_security_group_ingress_rule" "unknown_port" {
  cidr_ipv4   = "0.0.0.0/0"
  from_port   = var.port
  to_port     = var.port
  ip_protocol = "tcp"
}

resource "aws_vpc_security_group_ingress_rule" "unknown_cidr" {
  cidr_ipv4   = var.cidr
  from_port   = 22
  to_port     = 22
  ip_protocol = "tcp"
}

resource "aws_db_instance" "db" {
  publicly_accessible = false
}

resource "aws_lb_listener" "redirect" {
  protocol = "HTTP"

  default_action {
    type = "redirect"

    redirect {
      port        = "443"
      protocol    = "HTTPS"
      status_code = "HTTP_301"
    }
  }
}
