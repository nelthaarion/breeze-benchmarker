"""zz_launcher.py: the container entry point. One process owns the complete fixed pool;
importing server.py starts the harness (the ORM's store and the platform's HTTP layer)."""
import server  # noqa: F401 - importing starts the server
