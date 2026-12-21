.PHONY: run build clean

# There's no Vite and no page of its own here. A dev run answers 502 for
# everything but /healthz unless something is listening where vncURL points.
run:
	go run .

build:
	go build -trimpath -ldflags="-s -w" -o ../../bin/browser.bythewood.me .

clean:
	rm -f ../../bin/browser.bythewood.me
