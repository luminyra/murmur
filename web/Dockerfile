# The console as an nginx image. WARD_ISSUER is ward's issuer, where
# operators sign in, MURMUR_CONSOLE_APP the ID of the app they sign in to,
# which is console.app in murmur's configuration, and MURMUR_SERVER where
# murmur's API is: an address, or / for the console's own origin behind one
# reverse proxy. Build from this directory:
#
#	docker build -t murmur-console .
#	docker run -p 8080:80 -e WARD_ISSUER=https://auth.example.com \
#	  -e MURMUR_CONSOLE_APP=... -e MURMUR_SERVER=https://murmur.example.com murmur-console
FROM node:24-alpine AS build
WORKDIR /src
RUN corepack enable
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
COPY patches ./patches
RUN pnpm install --frozen-lockfile
COPY . .
RUN pnpm build

FROM nginx:1.29-alpine
COPY deploy/nginx.conf.template /etc/nginx/templates/default.conf.template
COPY deploy/config.envsh /docker-entrypoint.d/10-murmur-config.envsh
COPY --from=build /src/dist /usr/share/nginx/html
