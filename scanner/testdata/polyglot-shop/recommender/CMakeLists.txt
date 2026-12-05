cmake_minimum_required(VERSION 3.20)
project(recommender CXX)
add_executable(recommender src/server.cpp src/similarity.cpp)
