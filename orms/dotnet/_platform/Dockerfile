# PLATFORM-OWNED. Builds ANY .NET ORM identically; contributors cannot supply their own Dockerfile.
# Build context (assembled by the engine): platform/ = this directory, app/ = the ORM's files,
# queries.json = canonical SQL converted from orms/queries.yaml. The platform supplies the entry
# point (Program.cs), the harness types and the direct driver; the ORM contributes Store.cs plus
# a store.csproj that carries only its own dependencies.
ARG SDK_IMAGE=mcr.microsoft.com/dotnet/sdk:9.0
ARG RUNTIME_IMAGE=mcr.microsoft.com/dotnet/aspnet:9.0
FROM ${SDK_IMAGE} AS build
WORKDIR /src
COPY app/ ./
COPY platform/Program.cs platform/Harness.cs platform/Direct.cs platform/Directory.Build.props ./
COPY queries.json ./queries.json
RUN --mount=type=cache,target=/root/.nuget/packages \
    dotnet publish -c Release -o /out \
 && cp queries.json /out/queries.json \
 && mkdir -p /out/etc \
 && dotnet --version > /out/etc/runtime.txt \
 && (dotnet list package --include-transitive > /out/etc/deps.txt 2>&1 || true)
FROM ${RUNTIME_IMAGE}
WORKDIR /app
COPY --from=build /out/ /app/
COPY --from=build /out/etc /etc/bench
RUN useradd -u 65532 -r bench || true
USER 65532
ENTRYPOINT ["dotnet", "app.dll"]
