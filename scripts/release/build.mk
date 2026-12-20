# The three controlled commands may not yet have explicit root Makefile targets.
# Explicit targets in the requested revision take precedence over this fallback.
build-%:
	@case "$*" in \
	  airedale-admin) "$(GO)" -C services/airedale build -o "dist/$*" "./cmd/$*" ;; \
	  collie-health|collie-attest) "$(GO)" -C services/collie build -o "dist/$*" "./cmd/$*" ;; \
	  *) echo "Unknown release build target: $@" >&2; exit 1 ;; \
	esac
