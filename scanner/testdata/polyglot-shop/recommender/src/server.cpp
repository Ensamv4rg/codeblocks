#include "httplib.h"
#include "similarity.h"

int main() {
    httplib::Server svr;
    svr.Get("/recommendations", [](const httplib::Request& req, httplib::Response& res) {
        auto items = loadItems();
        auto ranked = Recommender::rank(items);
        res.set_content(toJson(ranked), "application/json");
    });
    svr.listen("0.0.0.0", 9000);
}
