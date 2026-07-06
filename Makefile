.PHONY: build run stop clean test

IMAGE_NAME=whisper-local-service
PORT=8080

build:
	docker build -t $(IMAGE_NAME) .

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
