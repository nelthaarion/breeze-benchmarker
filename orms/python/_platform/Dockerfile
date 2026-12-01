# PLATFORM-OWNED. Builds ANY Python ORM identically; contributors cannot supply their own Dockerfile.
# Build context (assembled by the engine): platform/ = this directory, app/ = the ORM's files,
# queries.json = canonical SQL converted from orms/queries.yaml.
ARG PYTHON_IMAGE=python:3.13-slim
FROM ${PYTHON_IMAGE}
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1
WORKDIR /app
COPY app/ ./
RUN --mount=type=cache,target=/root/.cache/pip \
    pip install --no-cache-dir -r requirements.txt \
 && mkdir -p /etc/bench \
 && python --version > /etc/bench/runtime.txt \
 && (pip freeze > /etc/bench/deps.txt 2>&1 || true)
# Platform files last: one process owns the complete fixed pool. The direct driver
# schedules synchronous Store calls up to the declared ORM concurrency.
COPY platform/harness.py platform/server.py platform/direct.py ./
COPY platform/launcher.py ./zz_launcher.py
COPY queries.json ./queries.json
RUN useradd -u 65532 -m bench
USER 65532
CMD ["python", "zz_launcher.py"]
