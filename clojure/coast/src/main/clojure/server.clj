(ns server
  (:require [coast])
  (:gen-class))

(def cached-queries {"abcdefgh" "abcdefgh" "ijklmnop" "ijklmnop" "qrstuvwx" "qrstuvwx"})
(defn response [body] (coast/render :text body))
(defn root [_] (response ""))
(defn user [request] (response (-> request :params :id)))
(defn post-user [_] (response ""))
(defn plaintext [_] (response "Hello, World!"))
(defn json-echo [request] (coast/render :json (coast/parse-json (:body request))))
(defn query [request] (response (get-in request [:params :seed] "")))
(defn path-param [request] (response (get-in request [:params :id] "")))
(defn cached-plaintext [_] (response "Hello, World!"))
(defn cached-query [request] (if-let [v (get cached-queries (get-in request [:params :key]))] (response v) (coast/render :text "")))
(def routes
  [[:get "/" root] [:get "/user/:id" user] [:post "/user" post-user]
   [:get "/bench/plaintext" plaintext] [:post "/bench/json" json-echo]
   [:get "/bench/query" query] [:get "/bench/path/:id" path-param]
   [:get "/bench/cached/plaintext" cached-plaintext]
   [:get "/bench/cached/query" cached-query]])
(def app (-> (coast/app routes) (coast/body-parser)))
(defn -main [& [port]] (coast/server app {:port (or port 3000)}))
