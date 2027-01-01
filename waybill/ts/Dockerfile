# Web, notifications and the simulator build from this file, each into its own image that holds all three.
# `args` in loco.yaml picks the one to run.
# Node runs the TypeScript files as they are.
FROM node:26.15.1-slim@sha256:a74d637856659a6f5bb7e8e815a0c9c0be1901711ae0d0279c1e8a53e8d0c27e
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --omit=dev --ignore-scripts
COPY src src
COPY public public
ENV NODE_ENV=production
USER node
ENTRYPOINT ["node"]
