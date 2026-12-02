The web app (phone and browser UI) is built into ui/dist by:

    scripts/build-web.sh        (cd frontend && npm install && npm run build:web)

gotong-server embeds whatever is in ui/dist when it is compiled. dist is not
committed; build it before building gotong-server.
