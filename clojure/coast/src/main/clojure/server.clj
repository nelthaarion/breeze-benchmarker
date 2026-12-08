(ns server
  (:require [coast])
  (:gen-class))

(defn text-response [body]
  {:status 200
   :headers {"content-type" "text/plain"}
   :body body})

(defn json-response [body]
  {:status 200
   :headers {"content-type" "application/json"}
   :body body})

(def cached-queries
  {"abcdefgh" "abcdefgh"
   "ijklmnop" "ijklmnop"
   "qrstuvwx" "qrstuvwx"})

(defn root [_]
  (text-response ""))

(defn user [request]
  (text-response (get-in request [:params "id"] "")))

(defn post-user [_]
  (text-response ""))

(defn plaintext [_]
  (text-response "Hello, World!"))

(defn json-workload [request]
  ;; Coast's built-in JSON middleware parses :body and preserves the exact
  ;; request bytes as :raw-body, which is the correct echo for this workload.
  (json-response (or (:raw-body request) "{}")))

(defn query-workload [request]
  (text-response (get-in request [:query-params :seed] "")))

(defn path-workload [request]
  (text-response (get-in request [:params "id"] "")))

(defn cached-plaintext [_]
  (text-response "Hello, World!"))

(defn cached-query [request]
  (if-let [value (get cached-queries (get-in request [:query-params :key]))]
    (text-response value)
    {:status 404
     :headers {"content-type" "text/plain"}
     :body ""}))

(def routes
  [[:get "/" root]
   [:get "/user/:id" user]
   [:post "/user" post-user]
   [:get "/bench/plaintext" plaintext]
   [:post "/bench/json" json-workload]
   [:get "/bench/query" query-workload]
   [:get "/bench/path/:id" path-workload]
   [:get "/bench/cached/plaintext" cached-plaintext]
   [:get "/bench/cached/query" cached-query]])

;; coast/app expects an options map containing :routes. It installs its own
;; JSON-body, query-parameter and response middleware; there is no
;; coast/body-parser API.
(def app
  (coast/app {:routes routes
              :logger false}))

(defn -main [& [port]]
  (coast/server app {:port (or (some-> port Long/parseLong) 3000)}))
