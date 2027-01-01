# The site. Nuxt builds into a folder that needs only Node to run.
FROM node:22-alpine AS build
WORKDIR /src
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund --ignore-scripts
COPY web/ ./
RUN npx nuxt prepare && npm run build

FROM node:22-alpine
WORKDIR /app
COPY --from=build /src/.output ./
ENV NODE_ENV=production HOST=0.0.0.0 PORT=3000
USER node
EXPOSE 3000
CMD ["node", "server/index.mjs"]
