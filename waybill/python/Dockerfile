# Pricing, documents and settlement build from this file, each into its own image that holds all three.
# `args` in loco.yaml picks the one to run.
FROM ghcr.io/astral-sh/uv:0.14.0@sha256:63f073253f2826c7776cfd6072c08003422c4ada0ed87c7edc734ad2358f2c7f AS uv

FROM python:3.15.3-slim@sha256:0f67aa500f18586fe4e9bb124c4431661e28e5254fddab76027fc8b8fc751b8a
COPY --from=uv /uv /bin/uv
WORKDIR /app
COPY pyproject.toml uv.lock ./
RUN uv sync --locked --no-dev --no-cache --compile-bytecode
COPY *.py ./
ENV PATH="/app/.venv/bin:$PATH" PYTHONUNBUFFERED=1 OTEL_PYTHON_FASTAPI_EXCLUDED_URLS="/healthz$"
USER 10001
# The SDK reads the OTEL_* variables Loco sets and instruments FastAPI, httpx, psycopg, boto3 and logging.
ENTRYPOINT ["opentelemetry-instrument"]
