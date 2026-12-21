# web

The HTTP layer every orchard site carries a copy of. This site uses the request
log, panic recovery, the log shipper and graceful shutdown from it, and checks
sessions itself in `signin.go` one directory up, since it refuses a connector.
