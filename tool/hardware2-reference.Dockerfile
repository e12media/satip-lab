FROM debian:trixie-slim AS build
RUN apt-get update && apt-get install -y --no-install-recommends \
    build-essential ca-certificates cmake git linux-libc-dev \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /src
RUN git init satpi && git -C satpi fetch --depth 1 \
    https://github.com/Barracuda09/SATPI.git 06ce49cf21603f75b69caf958f9dca1c2d2f1d7f \
    && git -C satpi checkout --detach FETCH_HEAD \
    && make -C satpi -j4
RUN git init minisatip && git -C minisatip fetch --depth 1 \
    https://github.com/catalinii/minisatip.git c810d6f21b7e4d26d73037af610532d0d29b42d0 \
    && git -C minisatip checkout --detach FETCH_HEAD \
    && cmake -S minisatip -B minisatip/build -DCMAKE_BUILD_TYPE=Release \
       -DVERSION_STRING=c810d6f -DLINUXDVB=OFF -DDDCI=OFF -DDVBCA=OFF \
       -DDVBCSA=OFF -DSRT=OFF -DBUILD_TESTING=OFF \
    && cmake --build minisatip/build -j4

FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends libstdc++6 pv \
    && rm -rf /var/lib/apt/lists/*
COPY --from=build /src/satpi/satpi /usr/local/bin/satpi
COPY --from=build /src/satpi/web/ /usr/local/share/satpi/
COPY --from=build /src/minisatip/build/minisatip /usr/local/bin/minisatip
COPY --from=build /src/minisatip/html/ /usr/local/share/minisatip/
USER 65532:65532
