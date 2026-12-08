class Home::Index < Lucky::Action
  accepted_formats [:plain_text], default: :plain_text

  get "/" do
    plain_text ""
  end
end

class Users::Create < Lucky::Action
  accepted_formats [:plain_text], default: :plain_text

  post "/user" do
    plain_text ""
  end
end

class Users::Show < Lucky::Action
  accepted_formats [:plain_text], default: :plain_text

  get "/user/:id" do
    plain_text id
  end
end

CACHED_QUERIES = {
  "abcdefgh" => "abcdefgh",
  "ijklmnop" => "ijklmnop",
  "qrstuvwx" => "qrstuvwx",
}

class Bench::Plaintext < Lucky::Action
  accepted_formats [:plain_text], default: :plain_text

  get "/bench/plaintext" do
    plain_text "Hello, World!"
  end
end

class Bench::JSON < Lucky::Action
  accepted_formats [:json], default: :json

  post "/bench/json" do
    raw_json params.body
  end
end

class Bench::Query < Lucky::Action
  accepted_formats [:plain_text], default: :plain_text

  get "/bench/query" do
    plain_text params.get(:seed)
  end
end

class Bench::Path < Lucky::Action
  accepted_formats [:plain_text], default: :plain_text

  get "/bench/path/:id" do
    plain_text id
  end
end

class Bench::CachedPlaintext < Lucky::Action
  accepted_formats [:plain_text], default: :plain_text

  get "/bench/cached/plaintext" do
    plain_text "Hello, World!"
  end
end

class Bench::CachedQuery < Lucky::Action
  accepted_formats [:plain_text], default: :plain_text

  get "/bench/cached/query" do
    value = CACHED_QUERIES[params.get?(:key).to_s]?
    value ? plain_text(value) : head(HTTP::Status::NOT_FOUND)
  end
end
