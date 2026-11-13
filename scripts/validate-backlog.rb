#!/usr/bin/env ruby
# Validates docs/planning/task-backlog*.md: YAML parses, ids unique, required
# fields present, dependencies resolve. Usage: ruby -Eutf-8 scripts/validate-backlog.rb
require "yaml"
ids = {}; all = []
Dir[File.join(__dir__, "..", "docs", "planning", "task-backlog*.md")].sort.each do |f|
  File.read(f, encoding: "utf-8").scan(/```yaml\n(.*?)```/m).flatten.each do |b|
    begin
      y = YAML.safe_load(b)
    rescue => e
      n = e.message[/line (\d+)/, 1].to_i
      abort("#{f}: #{e.message}\n#{b.lines[n - 1]}")
    end
    y.each { |t| abort("duplicate id #{t["id"]}") if ids[t["id"]]; ids[t["id"]] = f; all << t }
  end
end
req = %w[id title milestone priority dependencies scope allowed_paths acceptance_criteria validation agent_tier estimated_complexity]
errs = []
all.each do |t|
  miss = req - t.keys
  errs << "#{t["id"]}: missing #{miss.join(",")}" if miss.any?
  %w[scope allowed_paths acceptance_criteria validation].each do |k|
    errs << "#{t["id"]}: non-string item in #{k}" if (t[k] || []).any? { |i| !i.is_a?(String) }
  end
  (t["dependencies"] || []).each { |d| errs << "#{t["id"]}: unknown dependency #{d}" unless ids[d] || d =~ /\ADOC-00[123]\z/ }
end
puts "tasks=#{all.size}"
puts all.group_by { |t| t["milestone"] }.map { |k, v| "#{k}:#{v.size}" }.sort_by { |x| x[/\d+/].to_i }.join(" ")
puts all.group_by { |t| t["agent_tier"] }.map { |k, v| "tier#{k}:#{v.size}" }.sort.join(" ")
abort(errs.join("\n")) if errs.any?
puts "OK"
