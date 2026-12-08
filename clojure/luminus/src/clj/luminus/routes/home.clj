(ns luminus.routes.home
  (:require
   [clojure.java.io :as io]
   [ring.util.response]
   [ring.util.http-response :as response]
   [cheshire.core :as json]))

(def cached-queries {"abcdefgh" "abcdefgh" "ijklmnop" "ijklmnop" "qrstuvwx" "qrstuvwx"})
(defn index-page [_] {:body ""})
(defn user-page [{:keys [path-params]}] {:body (:id path-params)})
(defn user-post [_] {:body ""})
(defn plaintext [_] {:status 200 :headers {"Content-Type" "text/plain"} :body "Hello, World!"})
(defn json-workload [{:keys [body]}]
  {:status 200
   :headers {"Content-Type" "application/json"}
   :body (if body (slurp body) "{}")})
(defn query-workload [{:keys [query-params]}]
  {:headers {"Content-Type" "text/plain"} :body (get query-params "seed" "")})
(defn path-workload [{:keys [path-params]}]
  {:headers {"Content-Type" "text/plain"} :body (:id path-params)})
(defn cached-plaintext [_] {:headers {"Content-Type" "text/plain"} :body "Hello, World!"})
(defn cached-query [{:keys [query-params]}]
  (if-let [value (get cached-queries (get query-params "key"))]
    {:headers {"Content-Type" "text/plain"} :body value}
    {:status 404 :body ""}))

(defn home-routes []
  ["" {}
   ["/" {:get index-page}]
   ["/user" {:post user-post}]
   ["/user/:id" {:get user-page}]
   ["/bench/plaintext" {:get plaintext}]
   ["/bench/json" {:post json-workload}]
   ["/bench/query" {:get query-workload}]
   ["/bench/path/:id" {:get path-workload}]
   ["/bench/cached/plaintext" {:get cached-plaintext}]
   ["/bench/cached/query" {:get cached-query}]])
