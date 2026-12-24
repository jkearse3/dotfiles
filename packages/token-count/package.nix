{
  fetchurl,
  mkGoCli,
}:
let
  # A line for each token of o200k_base. OpenAI's tiktoken reads the same file.
  vocabulary = fetchurl {
    url = "https://openaipublic.blob.core.windows.net/encodings/o200k_base.tiktoken";
    hash = "sha256-RGqVOMtsNI41FhINfAiwn1fDZJXirP/+WaW/iwz7Gi0=";
  };
in
mkGoCli {
  name = "token-count";
  description = "Count o200k_base reference tokens in text inputs";
  variables.vocabularyPath = vocabulary;

  # The count is tiktoken's.
  installCheck = ''
    counted="$(echo "HTTPServer's reply: it isn't 1234567 €,  नमस्ते 中文 <|endoftext|>" | token-count -)"
    if [[ $counted != "stdin: 24 reference tokens (o200k_base)" ]]; then
      echo "token-count counted wrong: $counted" >&2
      exit 1
    fi
  '';
}
