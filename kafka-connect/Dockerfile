# Kafka Connect image for the Strimzi KafkaConnect in production: Strimzi's
# Kafka image plus the Debezium PostgreSQL connector, which includes the outbox
# event router. Keep the Strimzi and Kafka versions in step with the operator
# and the Kafka cluster in homelab-infra.
FROM quay.io/strimzi/kafka:1.3.1-kafka-4.3.2

ARG DEBEZIUM_VERSION=3.7.1.Final
ARG DEBEZIUM_SHA512=d118c8eb994153c9cb687ee9071d09d07b5a03aafc03f5d898bd8ffa86ba801342be30723736f8d2803ae4a708a33295335f54d9f1af99d8c348461579a85868

USER root:root
RUN curl -fsSL -o /tmp/debezium-postgres.tar.gz \
      "https://repo1.maven.org/maven2/io/debezium/debezium-connector-postgres/${DEBEZIUM_VERSION}/debezium-connector-postgres-${DEBEZIUM_VERSION}-plugin.tar.gz" \
 && echo "${DEBEZIUM_SHA512}  /tmp/debezium-postgres.tar.gz" | sha512sum -c - \
 && tar -xzf /tmp/debezium-postgres.tar.gz -C /opt/kafka/plugins \
 && rm /tmp/debezium-postgres.tar.gz
USER 1001
