# PLATFORM-OWNED. Builds ANY Java ORM identically; contributors cannot supply their own Dockerfile.
# Build context (assembled by the engine): platform/ = this directory, app/ = the ORM's files,
# queries.json = canonical SQL converted from orms/queries.yaml. The platform harness uses only
# the JDK (com.sun.net.httpserver + a bundled minimal JSON codec), so the ORM's pom.xml carries
# only its own dependencies.
ARG BUILD_IMAGE=maven:3.9-eclipse-temurin-21
ARG RUNTIME_IMAGE=eclipse-temurin:21-jre
FROM ${BUILD_IMAGE} AS build
WORKDIR /src
COPY app/pom.xml ./pom.xml
COPY platform/src/main/java/ ./src/main/java/
COPY app/*.java ./src/main/java/
COPY queries.json ./src/main/resources/queries.json
RUN --mount=type=cache,target=/root/.m2 \
    mvn -q -B -DskipTests package \
 && mkdir -p /out/etc /out/lib \
 && cp target/*.jar /out/app.jar \
 && mvn -q -B dependency:copy-dependencies -DincludeScope=runtime -DoutputDirectory=/out/lib \
 && (java -version 2>&1 | head -n 1 > /out/etc/runtime.txt) \
 && (mvn -q -B dependency:list -DincludeScope=runtime -DoutputFile=/out/etc/deps.txt 2>&1 || true)
FROM ${RUNTIME_IMAGE}
COPY --from=build /out/app.jar /app.jar
COPY --from=build /out/lib /app/lib
COPY --from=build /out/etc /etc/bench
RUN useradd -u 65532 -r bench
USER 65532
ENTRYPOINT ["java", "-cp", "/app.jar:/app/lib/*", "bench.Main"]
