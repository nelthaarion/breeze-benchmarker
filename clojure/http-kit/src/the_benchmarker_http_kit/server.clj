(ns the-benchmarker-http-kit.server
  (:gen-class)
  (:require [org.httpkit.server :as http-kit]
            [reitit.ring :as ring]
            [ring.middleware.params :refer [wrap-params]]))

(def cached-queries {"abcdefgh" "abcdefgh" "ijklmnop" "ijklmnop" "qrstuvwx" "qrstuvwx"})
(defn text-response [body] {:status 200 :headers {"content-type" "text/plain"} :body body})
(defn root [_] (text-response ""))
(defn create-user [_] (text-response ""))
(defn get-user [request] (text-response (get-in request [:path-params :id] "")))
(defn plaintext [_] (text-response "Hello, World!"))
(defn json-echo [request]
  {:status 200 :headers {"content-type" "application/json"}
   :body (slurp (:body request))})
(defn query [request] (text-response (get-in request [:query-params "seed"] "")))
(defn path-param [request] (text-response (get-in request [:path-params :id] "")))
(defn cached-plaintext [_] (text-response "Hello, World!"))
(defn cached-query [request]
  (if-let [value (get cached-queries (get-in request [:query-params "key"]))]
    (text-response value)
    {:status 404 :body ""}))
(def app
  (wrap-params
   (ring/ring-handler
   (ring/router
    [["/" {:get root}]
     ["/user" {:post create-user}]
     ["/user/:id" {:get get-user}]
     ["/bench/plaintext" {:get plaintext}]
     ["/bench/json" {:post json-echo}]
     ["/bench/query" {:get query}]
     ["/bench/path/:id" {:get path-param}]
     ["/bench/cached/plaintext" {:get cached-plaintext}]
     ["/bench/cached/query" {:get cached-query}]])
   (ring/create-default-handler))))
(defn -main [& _] (http-kit/run-server app {:ip "0.0.0.0" :port 3000}))
