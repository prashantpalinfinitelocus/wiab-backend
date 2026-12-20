# Strapi runs in develop mode on purpose: the Content-Type Builder only works there, and that is how editors add fields.
FROM node:22-alpine
RUN apk add --no-cache python3 make g++ vips-dev
WORKDIR /srv/app
ENV HOME=/tmp NODE_ENV=development
COPY package.json package-lock.json .npmrc ./
RUN npm install --no-audit --no-fund
COPY . .
# The container runs as the host user (see docker-compose.yml) so files the builder writes stay deletable by git checkouts.
RUN chmod -R a+rwX /srv/app
USER node
EXPOSE 1337
CMD ["npm", "run", "develop", "--", "--no-watch-admin"]
