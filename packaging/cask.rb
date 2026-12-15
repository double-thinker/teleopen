# Generate a local cask for development or use an HTTPS artifact host.
require "digest"
require "uri"

version, archive = ARGV
abort "Expected a version and a ZIP file" unless version && archive && File.file?(archive)
abort "Expected X.Y.Z" unless version.match?(/\A\d+\.\d+\.\d+\z/)
url = ENV.fetch("TELEOPEN_ZIP_URL") do
  "file://" + URI::DEFAULT_PARSER.escape(File.expand_path(archive))
end
uri = URI.parse(url)
abort "Expected a local or HTTPS archive without credentials" unless
  %w[file https].include?(uri.scheme) && !uri.userinfo && !uri.query && !uri.fragment
values = { "VERSION" => version, "URL" => url, "SHA256" => Digest::SHA256.file(archive).hexdigest }
template = File.read(File.join(__dir__, "teleopen.rb.in"))
puts template.gsub(/"@(\w+)@"/) { values.fetch(Regexp.last_match(1)).dump }
