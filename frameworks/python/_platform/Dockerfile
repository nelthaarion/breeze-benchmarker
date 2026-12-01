# PLATFORM-OWNED. Builds ANY Python framework identically; contributors cannot supply their own Dockerfile.
# Build context (assembled by the engine): platform/ = this directory, app/ = the framework's files.
ARG PYTHON_IMAGE=python:3.13-slim
FROM ${PYTHON_IMAGE}
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1
RUN apt-get update && apt-get install -y --no-install-recommends git ca-certificates \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY app/ ./
# The framework's requirements (the framework itself) plus the platform's application servers:
# uvicorn for ASGI `app`, gunicorn for WSGI `application`. One of the two is used at runtime.
RUN --mount=type=cache,target=/root/.cache/pip \
    pip install --no-cache-dir -r requirements.txt uvicorn gunicorn \
 && mkdir -p /etc/bench \
 && { python --version; } > /etc/bench/runtime.txt \
 && (pip freeze > /etc/bench/deps.txt 2>&1 || true)
# Platform file last: it always wins over anything in app/. It starts one worker per CPU
# (uvicorn --workers / gunicorn --workers), so a Python framework uses the whole machine
# exactly like a Go or Rust server does.
COPY platform/launcher.py ./zz_launcher.py
USER 65532:65532
CMD ["python", "zz_launcher.py"]
