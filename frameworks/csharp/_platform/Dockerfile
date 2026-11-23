# PLATFORM-OWNED. Builds ANY C# framework identically; contributors cannot supply their own Dockerfile.
# Build context (assembled by the engine): platform/ = this directory, app/ = the framework's files.
# Slim images only: small build base, minimal runtime stage.
ARG DOTNET_SDK_IMAGE=mcr.microsoft.com/dotnet/sdk:10.0-alpine
ARG DOTNET_RUNTIME_IMAGE=mcr.microsoft.com/dotnet/runtime:10.0-alpine
FROM ${DOTNET_SDK_IMAGE} AS build
ENV DOTNET_CLI_TELEMETRY_OPTOUT=1 DOTNET_NOLOGO=1
WORKDIR /src
COPY app/ ./
RUN --mount=type=cache,target=/root/.nuget/packages \
    dotnet publish bench.csproj -c Release -o /out/app -p:UseAppHost=false -p:DebugType=none -p:InvariantGlobalization=true \
 && mkdir -p /out/etc \
 && dotnet --version > /out/etc/runtime.txt \
 && (dotnet list bench.csproj package > /out/etc/deps.txt 2>&1 || true)

FROM ${DOTNET_RUNTIME_IMAGE}
ENV DOTNET_EnableDiagnostics=0 DOTNET_gcServer=0
COPY --from=build /out/app /app
COPY --from=build /out/etc /etc/bench
USER 1654
ENTRYPOINT ["dotnet", "/app/bench.dll"]
