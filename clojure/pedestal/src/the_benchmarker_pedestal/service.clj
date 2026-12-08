(ns the-benchmarker-pedestal.service
  (:require [io.pedestal.http :as http]
            [io.pedestal.http.body-params :as body-params]))

(def empty-response {:status 200 :headers {"content-type" "text/plain"} :body ""})
(defn success-response [body] {:status 200 :headers {"content-type" "text/plain"} :body body})
(defn user [_] empty-response)
(defn home-page [_] empty-response)
(defn get-user [request]
  (success-response (or (get-in request [:path-params :id])
                        (get-in request [:path-params "id"])
                        "")))
(def cached-queries {"abcdefgh" "abcdefgh" "ijklmnop" "ijklmnop" "qrstuvwx" "qrstuvwx"})
(defn plaintext [_] (success-response "Hello, World!"))
(defn request-body-string [body]
  (cond
    (nil? body) "{}"
    (instance? java.io.InputStream body) (slurp body)
    (string? body) body
    :else (str body)))
(defn json-workload [request]
  {:status 200 :headers {"content-type" "application/json"}
   :body (request-body-string (:body request))})
(defn query-workload [request]
  (success-response (or (get-in request [:query-params "seed"])
                        (get-in request [:query-params :seed])
                        "")))
(defn path-workload [request]
  (success-response (or (get-in request [:path-params :id])
                        (get-in request [:path-params "id"])
                        "")))
(defn cached-plaintext [_] (success-response "Hello, World!"))
(defn cached-query [request]
  (let [key (or (get-in request [:query-params "key"])
                (get-in request [:query-params :key]))]
    (if-let [value (get cached-queries key)]
      (success-response value)
      {:status 404 :headers {"content-type" "text/plain"} :body ""})))

(def common-interceptors [(body-params/body-params) http/html-body])
(def routes
  #{["/" :get (conj common-interceptors `home-page)]
    ["/user" :post (conj common-interceptors `user)]
    ["/user/:id" :get (conj common-interceptors `get-user)]
    ["/bench/plaintext" :get (conj common-interceptors `plaintext)]
    ["/bench/json" :post [`json-workload]]
    ["/bench/query" :get (conj common-interceptors `query-workload)]
    ["/bench/path/:id" :get (conj common-interceptors `path-workload)]
    ["/bench/cached/plaintext" :get (conj common-interceptors `cached-plaintext)]
    ["/bench/cached/query" :get (conj common-interceptors `cached-query)]})

(def service {:env :prod
              ::http/routes routes
              ::http/resource-path "/public"
              ::http/type :jetty
              ::http/port 3000
              ::http/host "0.0.0.0"
              ::http/container-options {:h2c? true :h2? false :ssl? false}})
