.PHONY: test package run clean ping connect set

test:
	mvn test

package:
	mvn package

run: package
	java -jar target/redis-server-demo-0.1.0.jar

ping:
	redis-cli -p 6378 ping

connect:
	redis-cli -p 6378

set:
	redis-cli -p 6378 SET admin ahmed

clean:
	mvn clean
