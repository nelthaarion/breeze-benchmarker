(ns d.server
  (:require [com.appsflyer.donkey.core :as donkey-core]
            [com.appsflyer.donkey.server :as donkey-server]
            [clojure.string :as str])
  (:import (java.net URLDecoder))
  (:gen-class)
  (:import (io.vertx.core.impl.cpu CpuCoreSensor)))

(defn bytes-of [value]
  (.getBytes (str (or value "")) "UTF-8"))

(defn response [body & [content-type]]
  {:status 200
   :headers {"content-type" (or content-type "text/plain")}
   :body (bytes-of body)})

(def empty-response (response ""))
(def cached-queries {"abcdefgh" "abcdefgh" "ijklmnop" "ijklmnop" "qrstuvwx" "qrstuvwx"})

(defn- handler [f]
  (fn [req res _] (res (f req))))

(defn get-root [_] empty-response)
(defn get-user [req] (response (get-in req [:path-params "id"] "")))
(defn post-user [_] empty-response)
(defn plaintext [_] (response "Hello, World!"))
(defn request-body-string [body]
  (cond
    (nil? body) "{}"
    (string? body) body
    (instance? (Class/forName "[B") body) (String. ^bytes body "UTF-8")
    (instance? java.io.InputStream body) (slurp body)
    :else (str body)))
(defn json-workload [req]
  (response (request-body-string (:body req)) "application/json"))
(defn query-params [query-string]
  (if (seq query-string)
    (into {}
          (map (fn [part]
                 (let [[key value] (str/split part #"=" 2)]
                   [(URLDecoder/decode key "UTF-8")
                    (URLDecoder/decode (or value "") "UTF-8")]))
               (str/split query-string #"&")))
    {}))
(defn query-workload [req]
  (response (get (query-params (:query-string req)) "seed" "")))
(defn path-workload [req] (response (get-in req [:path-params "id"] "")))
(defn cached-plaintext [_] (response "Hello, World!"))
(defn cached-query [req]
  (if-let [value (get cached-queries (get (query-params (:query-string req)) "key")])
    (response value)
    {:status 404 :headers {"content-type" "text/plain"} :body (bytes-of "")}))

(def routes
  [{:methods [:get] :path "/" :handler (handler get-root)}
   {:methods [:get] :path "/user/:id" :handler (handler get-user)}
   {:methods [:post] :path "/user" :handler (handler post-user)}
   {:methods [:get] :path "/bench/plaintext" :handler (handler plaintext)}
   {:methods [:post] :path "/bench/json" :handler (handler json-workload)}
   {:methods [:get] :path "/bench/query" :handler (handler query-workload)}
   {:methods [:get] :path "/bench/path/:id" :handler (handler path-workload)}
   {:methods [:get] :path "/bench/cached/plaintext" :handler (handler cached-plaintext)}
   {:methods [:get] :path "/bench/cached/query" :handler (handler cached-query)}])

(defn -main [& _]
  (let [concurrency (max 1 (- (CpuCoreSensor/availableProcessors) 1))]
    (-> (donkey-core/create-donkey {:event-loops concurrency})
        (donkey-core/create-server {:port 3000
                                    :routes routes
                                    :instances concurrency
                                    :compression false
                                    :decompression false
                                    :date-header true
                                    :server-header true
                                    :keep-alive true})
        (donkey-server/start-sync))))
