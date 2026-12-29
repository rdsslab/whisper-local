.PHONY: build push run stop clean test

IMAGE_NAME=whisper-local-service
DOCKER_REPO=edwinspire/whisper-local
VERSION=1.1.0
PORT=8080

build:
	docker build --build-arg VERSION=$(VERSION) -t $(IMAGE_NAME):$(VERSION) .

push:
	docker build --build-arg VERSION=$(VERSION) -t $(DOCKER_REPO):$(VERSION) -t $(DOCKER_REPO):latest .
	docker push $(DOCKER_REPO):$(VERSION)
	docker push $(DOCKER_REPO):latest

run:
	docker run -d \
		--name $(IMAGE_NAME) \
		-p $(PORT):8080 \
		-v $$(pwd)/models:/app/models \
		-v $$(pwd)/tmp:/app/tmp \
		--env-file .env \
		$(IMAGE_NAME)

stop:
	docker stop $(IMAGE_NAME) || true
	docker rm $(IMAGE_NAME) || true

clean:
	rm -rf tmp/*
	rm -f whisper-service

test:
	go test -v ./internal/...
