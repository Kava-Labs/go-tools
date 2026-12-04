AWS:=aws
AWS_REGION:=us-east-1
AWS_ACCOUNT_ID ?= $(shell $(AWS) sts get-caller-identity --query 'Account' --output text)
DOCKER:=docker
IMAGE_NAME:=alerts
COMMIT_ID_SHORT:=$(shell git rev-parse --short HEAD)
DOCKER_REPOSITORY_URL = $(AWS_ACCOUNT_ID).dkr.ecr.$(AWS_REGION).amazonaws.com/$(IMAGE_NAME)

install:
	go install

.PHONY: docker-login
docker-login:
	$(AWS) ecr get-login-password --region $(AWS_REGION) | \
	$(DOCKER) login --username AWS --password-stdin \
	$(AWS_ACCOUNT_ID).dkr.ecr.$(AWS_REGION).amazonaws.com

.PHONY: docker-build
docker-build:
	$(DOCKER) buildx build --platform=linux/amd64 --load -t $(IMAGE_NAME):$(COMMIT_ID_SHORT) .

.PHONY: docker-tag
docker-tag:
	$(DOCKER) tag $(IMAGE_NAME):$(COMMIT_ID_SHORT) $(DOCKER_REPOSITORY_URL):$(COMMIT_ID_SHORT)

.PHONY: docker-push
docker-push:
	$(DOCKER) push $(DOCKER_REPOSITORY_URL):$(COMMIT_ID_SHORT)
