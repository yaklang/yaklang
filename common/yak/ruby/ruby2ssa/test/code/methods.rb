def add(a, b)
  a + b
end

def emit(value)
  puts value
end

class Service
  def initialize(name)
    @name = name
  end

  def show(value)
    puts @name
    puts value
  end
end

result = add(1, 2)
emit(result)
service = Service.new("demo")
service.show(result)
