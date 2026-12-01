"""Platform-owned entry point: the ORM contributes store.py, everything else is harness.py."""
from harness import run
import store

run(store.create)
