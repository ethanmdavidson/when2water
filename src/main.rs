use rocket::get;
use rocket::launch;
use rocket::routes;

#[get("/")]
fn index() -> &'static str {
    "Welcome to the when2water API."
}

#[launch]
fn rocket() -> _ {
    rocket::build().mount("/", routes![index])
}
