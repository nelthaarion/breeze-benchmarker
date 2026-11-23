# PLATFORM-OWNED. Builds ANY Java framework identically; contributors cannot supply their own Dockerfile.
# Build context (assembled by the engine): platform/ = this directory, app/ = the framework's files.
# Slim images only: small build base, minimal runtime stage.
ARG MAVEN_IMAGE=maven:3-eclipse-temurin-21-alpine
ARG ALPINE_IMAGE=alpine:3
FROM ${MAVEN_IMAGE} AS build
WORKDIR /src
COPY app/ ./
# Flat layout: the platform puts the sources where Maven expects them.
RUN mkdir -p src/main/java && mv ./*.java src/main/java/
RUN --mount=type=cache,target=/root/.m2 \
    mvn -q -B -DskipTests package dependency:copy-dependencies -DoutputDirectory=/out/app/lib \
 && cp target/bench.jar /out/app/bench.jar \
 && mkdir -p /out/etc \
 && java -version 2>&1 | head -n 1 > /out/etc/runtime.txt \
 && (ls /out/app/lib > /out/etc/deps.txt 2>&1 || true)
# A trimmed JRE (only the modules the application needs) keeps the image small.
RUN mods="$(jdeps --ignore-missing-deps --multi-release 21 --print-module-deps --class-path '/out/app/lib/*' /out/app/bench.jar 2>/dev/null || echo java.base)" \
 && jlink --add-modules "$mods,jdk.unsupported,java.management,java.naming,jdk.net,jdk.crypto.ec" \
      --strip-debug --no-man-pages --no-header-files --compress=zip-6 --output /out/jre

FROM ${ALPINE_IMAGE}
COPY --from=build /out/jre /jre
COPY --from=build /out/app /app
COPY --from=build /out/etc /etc/bench
USER 65532:65532
ENTRYPOINT ["/jre/bin/java", "-cp", "/app/bench.jar:/app/lib/*", "Main"]
