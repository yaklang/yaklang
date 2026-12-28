items = [1, 2, 3]
settings = { a: 10, "b" => 20 }
puts items[0]
puts settings[:a]
puts settings["b"]
items.each do |item|
  puts item
end
